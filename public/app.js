const root = document.querySelector('#app');
const keys = ['values_others', 'teamwork', 'excellence', 'brand_ambassador', 'growth_mindset'];
const names = ['Values Others', 'Teamwork', 'Excellence (Do Your Best)', 'Brand Ambassador', 'Growth Mindset'];
const days = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'];
const pages = [['candidate', 'Candidate'], ['availability', 'Availability'], ['face_to_face', 'Face to face'], ['final', 'Final interview']];
const points = {A: 4, B: 3, C: 2, D: 1, F: 0};
const today = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };
const esc = value => String(value ?? '').replace(/[&<>"']/g, char => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[char]));
const input = (label, path, value = '', type = 'text', extra = '') => `<label for="${path}">${label}</label><input id="${path}" data-path="${path}" type="${type}" value="${esc(value)}" ${extra}>`;
const area = (label, path, value = '') => `<label for="${path}">${label}</label><textarea id="${path}" data-path="${path}" rows="3">${esc(value)}</textarea>`;
const select = (label, path, value, options) => `<label for="${path}">${label}</label><select id="${path}" data-path="${path}"><option value="">Select</option>${options.map(option => `<option value="${esc(option)}" ${option === value ? 'selected' : ''}>${esc(option)}</option>`).join('')}</select>`;
const scoreSelect = (path, value, name) => `<select id="${path}" data-path="${path}" aria-label="Score for ${esc(name)}"><option value="">Grade</option>${['A', 'B', 'C', 'D', 'F'].map(option => `<option value="${option}" ${option === value ? 'selected' : ''}>${option}</option>`).join('')}</select>`;
const grade = answers => {
  const values = keys.map(key => points[answers?.[key]?.score]).filter(value => value !== undefined);
  if (!values.length) return {letter: '', average: '', count: 0};
  const average = values.reduce((sum, value) => sum + value, 0) / values.length;
  return {letter: ['F', 'D', 'C', 'B', 'A'][Math.round(average)], average: average.toFixed(1), count: values.length};
};
const toTimeValue = value => {
  const raw = String(value || '').trim();
  const twentyFour = raw.match(/^([01]\d|2[0-3]):([0-5]\d)$/);
  if (twentyFour) return raw;
  const twelveHour = raw.match(/^(1[0-2]|[1-9])(?::([0-5]\d))?\s*(AM|PM)$/i);
  if (!twelveHour) return '';
  const hour = Number(twelveHour[1]) % 12 + (twelveHour[3].toUpperCase() === 'PM' ? 12 : 0);
  return `${String(hour).padStart(2, '0')}:${twelveHour[2] || '00'}`;
};
const validHalfHourTime = value => {
  const time = toTimeValue(value);
  return time !== '' && ['00', '30'].includes(time.slice(3));
};
const displayTime = value => {
  const time = toTimeValue(value);
  if (!time) return '—';
  const hour = Number(time.slice(0, 2));
  return `${hour % 12 || 12}:${time.slice(3)} ${hour < 12 ? 'AM' : 'PM'}`;
};
const availabilityDayComplete = value => value?.status === 'unavailable' || (value?.status === 'available' && validHalfHourTime(value.start) && validHalfHourTime(value.end));

let card = null;
let page = 'candidate';
let copySource = '', copiedDays = new Set(), editingDay = '';
let view = window.location.hash === '#/team' ? 'team' : 'scorecards';
let message = '';
let error = false;
let account = null, csrf = '', cardId = null, revision = 0, savedCard = null;
let queue = [], users = [], missing = [], stage = 'New', dirty = new Set(), saveTimer = null, saving = null, exportToken = '', deleteMode = false;
const clone = value => structuredClone(value);
const valueAt = (obj, path) => path.split('.').reduce((v, key) => v?.[key], obj);
function putAt(obj, path, value) { const parts = path.split('.'); let target = obj; for (const key of parts.slice(0, -1)) target = target[key] ??= {}; target[parts.at(-1)] = value; }
function changed(path) { dirty.add(path); syncExportState(); syncSectionProgress(); clearTimeout(saveTimer); saveTimer = setTimeout(() => saveCard().catch(cause => status(cause.message, true)), 650); }
async function api(path, options = {}) { const response = await fetch(path, {...options, headers: {...(options.body instanceof FormData ? {} : {'Content-Type':'application/json'}), ...(csrf ? {'X-CSRF-Token':csrf} : {}), ...options.headers}}); if (response.status === 401 && path !== '/api/login') { account = null; card = null; render(); throw Error('Session expired. Please sign in.'); } return response; }
async function jsonResponse(response) { const data = await response.json(); if (!response.ok) throw Error(data.error || 'Request failed.'); return data; }
function cardFromPayload(data) { cardId = data.id; revision = data.revision; card = prepareCard(data.card); savedCard = clone(card); stage = data.stage; missing = data.missing || []; dirty.clear(); copySource = ''; copiedDays.clear(); editingDay = ''; }
async function saveCard() {
  clearTimeout(saveTimer); if (!card || !dirty.size) return;
  if (saving) { await saving; if (dirty.size) return saveCard(); return; }
  const paths = [...dirty], draft = clone(savedCard), base = clone(savedCard), previous = revision; for (const path of paths) putAt(draft,path,valueAt(card,path));
  saving = (async () => {
    let merged = false; let response = await api(`/api/scorecards/${cardId}`, {method:'PUT', body:JSON.stringify({card:draft,revision:previous})});
    if (response.status === 409) {
      merged = true; const latest = await response.json();
      const overlap = paths.filter(path => path !== 'last_section' && JSON.stringify(valueAt(base,path)) !== JSON.stringify(valueAt(latest.card,path)));
      if (overlap.length) { showDialog(`<h2>Shared edit conflict</h2><p>Another person changed ${overlap.length === 1 ? 'the same field' : 'some of the same fields'}. Your edit is still on screen. Reload this scorecard to review the latest saved version.</p><div class="dialog-actions"><button type="button" id="keep-edit">Keep my edit on screen</button><button type="button" id="reload-card" class="primary">Reload saved version</button></div>`); root.querySelector('#keep-edit').onclick=closeDialog; root.querySelector('#reload-card').onclick=async()=>{ closeDialog(); await openCard(cardId); }; throw Error('Shared edit conflict. Review the dialog.'); }
      for (const path of paths) putAt(latest.card,path,valueAt(draft,path));
      response = await api(`/api/scorecards/${cardId}`, {method:'PUT',body:JSON.stringify({card:latest.card,revision:latest.revision})});
      if (response.status === 409) throw Error('The scorecard changed again. Reload and try saving.');
    }
    const data = await jsonResponse(response); revision = data.revision; savedCard = clone(prepareCard(data.card)); stage = data.stage; missing = data.missing || []; 
    for (const path of paths) if (JSON.stringify(valueAt(card,path)) === JSON.stringify(valueAt(draft,path))) dirty.delete(path); if (!dirty.size) card = clone(savedCard); if (merged && !dirty.size) { render(); status('Merged your changes with a teammate’s update.'); }
    syncExportState(); syncSectionProgress();
  })();
  try { await saving; } finally { saving = null; syncExportState(); }
}


function prepareCard(data) {
  if (!data.first_name && !data.last_name && data.candidate_name) {
    const [first, ...rest] = data.candidate_name.trim().split(/\s+/);
    data.first_name = first || '';
    data.last_name = rest.join(' ');
  }
  if (!data.phone_area && !data.phone_prefix && !data.phone_line && data.phone) {
    const digits = String(data.phone).replace(/\D/g, '');
    if (digits.length === 10) {
      data.phone_area = digits.slice(0, 3);
      data.phone_prefix = digits.slice(3, 6);
      data.phone_line = digits.slice(6);
    } else if (digits.length === 7) {
      data.phone_area = '';
      data.phone_prefix = digits.slice(0, 3);
      data.phone_line = digits.slice(3);
    }
  }
  if (data.location === 'South Rhodes') data.location = 'Southroads';
  data.location = ['Southroads', 'Utica'].includes(data.location) ? data.location : '';
  const rate = String(data.pay_rate || '').replace(/^\$/, '');
  data.pay_rate = rate !== '' && Number.isFinite(Number(rate)) && Number(rate) >= 0 ? `$${Number(rate).toFixed(2)}` : '';
  data.availability ??= {};
  delete data.availability.sunday;
  for (const day of days) if (Object.hasOwn(data.availability, day)) {
    const status = data.availability[day]?.status === 'unavailable' ? 'unavailable' : 'available';
    data.availability[day] = {
      status,
      start: status === 'available' ? toTimeValue(data.availability[day]?.start) : '',
      end: status === 'available' ? toTimeValue(data.availability[day]?.end) : ''
    };
  }
  data.interviews ??= {};
  for (const stage of ['face_to_face', 'final']) {
    const interview = data.interviews[stage] ??= {};
    interview.answers ??= {};
    interview.recommendation = ['Hire', 'Do not hire', 'Need to discuss further'].includes(interview.recommendation) ? interview.recommendation : '';
    for (const key of keys) {
      const answer = interview.answers[key] ??= {};
      answer.score = Object.hasOwn(points, answer.score) ? answer.score : '';
    }
    interview.overall_score = grade(interview.answers).letter;
  }
  return data;
}

function sectionProgress(section) {
  if (!card) return {done: 0, total: 0};
  if (section === 'candidate') {
    const phone = [card.phone_area, card.phone_prefix, card.phone_line];
    const rate = String(card.pay_rate ?? '').replace(/^\$/, '').trim();
    const items = [
      !!String(card.first_name || '').trim(),
      !!String(card.last_name || '').trim(),
      /^\d{3}$/.test(phone[0] || '') && /^\d{3}$/.test(phone[1] || '') && /^\d{4}$/.test(phone[2] || ''),
      ['Southroads', 'Utica'].includes(card.location),
      !!String(card.pay_band || '').trim(),
      rate !== '' && Number.isFinite(Number(rate)) && Number(rate) >= 0
    ];
    return {done: items.filter(Boolean).length, total: items.length};
  }
  if (section === 'availability') {
    return {done: days.filter(day => availabilityDayComplete(card.availability?.[day])).length, total: days.length};
  }
  const interview = card.interviews?.[section] || {};
  const date = interview.date || '';
  let validDate = false;
  if (/^\d{4}-\d{2}-\d{2}$/.test(date)) {
    const parsed = new Date(`${date}T00:00:00Z`);
    validDate = !Number.isNaN(parsed.getTime()) && parsed.toISOString().slice(0, 10) === date;
  }
  const items = [
    validDate,
    !!String(interview.interviewer || '').trim(),
    ['Hire', 'Do not hire', 'Need to discuss further'].includes(interview.recommendation),
    !!String(interview.comments || '').trim(),
    ...keys.flatMap(key => [Object.hasOwn(points, interview.answers?.[key]?.score), !!String(interview.answers?.[key]?.comments || '').trim()])
  ];
  return {done: items.filter(Boolean).length, total: items.length};
}
function syncSectionProgress() {
  root.querySelectorAll('.section-links [data-page]').forEach(button => {
    const {done, total} = sectionProgress(button.dataset.page);
    button.querySelector('.section-count').textContent = `${done}/${total}`;
    button.setAttribute('aria-label', `${pages.find(([key]) => key === button.dataset.page)[1]}, ${done} of ${total} items complete`);
  });
}

function sectionHasData(section) {
  if (section === 'candidate') return !![card.candidate_name, card.phone, card.location, card.pay_band, card.pay_rate].some(Boolean);
  if (section === 'availability') return days.some(day => Object.hasOwn(card.availability || {}, day));
  const interview = card.interviews?.[section] || {};
  return !![interview.interviewer, interview.recommendation, interview.comments, ...keys.flatMap(key => [interview.answers?.[key]?.score, interview.answers?.[key]?.comments])].some(Boolean);
}

function resumePage() {
  if (pages.some(([key]) => key === card.last_section)) return card.last_section;
  return [...pages].reverse().find(([key]) => sectionHasData(key))?.[0] || 'candidate';
}

function setPage(next) {
  if (next !== 'availability') { copySource = ''; copiedDays.clear(); editingDay = ''; }
  page = next;
  render();
  window.scrollTo(0, 0);
}

function status(text, isError = false) {
  message = text; error = isError;
  const element = root.querySelector('#message');
  if (element) { element.textContent = text; element.className = isError ? 'error' : 'success'; } const dialog = root.querySelector('.dialog'); if (dialog && isError) { let note=dialog.querySelector('.dialog-error'); if (!note) { note=document.createElement('p'); note.className='dialog-error error'; dialog.append(note); } note.textContent=text; }
}

function candidatePage() {
  return `<div class="page-heading"><span class="eyebrow">01 / 04</span><h1>Candidate details</h1><p>Start with the information that follows the candidate through both interviews.</p></div><div class="panel"><div class="candidate-grid"><div>${input('First name', 'first_name', card.first_name, 'text', 'autocomplete="given-name"')}</div><div>${input('Last name', 'last_name', card.last_name, 'text', 'autocomplete="family-name"')}</div><div class="phone-group"><span id="phone-label" class="field-label">Phone number</span><div class="phone-inputs" role="group" aria-labelledby="phone-label"><label class="sr-only" for="phone_area">Area code</label><input id="phone_area" data-path="phone_area" type="tel" inputmode="numeric" maxlength="3" autocomplete="tel-area-code" data-phone aria-label="Area code" placeholder="000" value="${esc(card.phone_area)}"><label class="sr-only" for="phone_prefix">Next three digits</label><input id="phone_prefix" data-path="phone_prefix" type="tel" inputmode="numeric" maxlength="3" autocomplete="tel-local-prefix" data-phone aria-label="Next three digits" placeholder="000" value="${esc(card.phone_prefix)}"><label class="sr-only" for="phone_line">Last four digits</label><input id="phone_line" data-path="phone_line" type="tel" inputmode="numeric" maxlength="4" autocomplete="tel-local-suffix" data-phone aria-label="Last four digits" placeholder="0000" value="${esc(card.phone_line)}"></div></div><div>${select('Location', 'location', card.location, ['Southroads', 'Utica'])}</div><div>${input('Pay band', 'pay_band', card.pay_band)}</div><div><label for="pay_rate">Pay rate</label><div class="currency"><span aria-hidden="true">$</span><input id="pay_rate" data-path="pay_rate" type="number" min="0" step="0.01" inputmode="decimal" placeholder="0.00" value="${esc(String(card.pay_rate || '').replace(/^\$/, ''))}"><span class="currency-unit">/ hour</span></div></div></div></div>`;
}

function availabilityTimePicker(day, edge, value) {
  const time = validHalfHourTime(value) ? toTimeValue(value) : '';
  const hour = time ? Number(time.slice(0, 2)) : 0;
  const clock = time ? `${hour % 12 || 12}:${time.slice(3)}` : '';
  const period = time ? (hour < 12 ? 'AM' : 'PM') : '';
  const id = `${day}-${edge}`;
  const times = Array.from({length:12}, (_, index) => index || 12).flatMap(number => ['00','30'].map(minute => `${number}:${minute}`));
  return `<div class="time-pair ${edge}"><label for="${id}-clock">${edge === 'start' ? 'Start' : 'End'} time</label><div class="time-selects"><select id="${id}-clock" data-clock="${day}.${edge}" aria-label="${day} ${edge} time"><option value="">Time</option>${times.map(option => `<option value="${option}" ${clock === option ? 'selected' : ''}>${option}</option>`).join('')}</select><select data-period="${day}.${edge}" aria-label="${day} ${edge} AM or PM"><option value="">—</option><option value="AM" ${period === 'AM' ? 'selected' : ''}>AM</option><option value="PM" ${period === 'PM' ? 'selected' : ''}>PM</option></select></div></div>`;
}
function availabilitySummary(day) {
  const value = card.availability?.[day];
  if (value?.status === 'unavailable') return 'Unavailable';
  if (availabilityDayComplete(value)) return `${displayTime(value.start)} to ${displayTime(value.end)}`;
  return value?.status === 'available' ? 'Add working hours' : 'Needs review';
}
function availabilityPage() {
  if (copySource && !availabilityDayComplete(card.availability?.[copySource])) { copySource = ''; copiedDays.clear(); }
  const completed = days.filter(day => availabilityDayComplete(card.availability?.[day])).length;
  const source = card.availability?.[copySource];
  const sourceName = copySource ? copySource[0].toUpperCase() + copySource.slice(1) : '';
  const remaining = days.filter(day => day !== copySource && !copiedDays.has(day));
  const editorValue = card.availability?.[editingDay];
  const editorName = editingDay ? editingDay[0].toUpperCase() + editingDay.slice(1) : '';
  const editor = !copySource && editingDay ? `<section class="availability-editor panel" id="day-editor"><div class="day-editor-heading"><div><span class="eyebrow">DAY AVAILABILITY</span><h2>${editorName}</h2></div><div class="day-editor-actions"><button type="button" id="close-day-editor">Done</button><button type="button" id="copy-from-editor" class="primary" ${availabilityDayComplete(editorValue) ? '' : 'disabled title="Complete this day before copying"'}>Copy</button></div></div><fieldset class="availability-radios"><legend class="sr-only">${editorName} availability</legend><label><input type="radio" name="availability-${editingDay}" data-day-status="${editingDay}" value="unavailable" ${editorValue?.status === 'unavailable' ? 'checked' : ''}>Unavailable</label><label><input type="radio" name="availability-${editingDay}" data-day-status="${editingDay}" value="available" ${editorValue?.status === 'available' ? 'checked' : ''}>Available</label></fieldset>${editorValue?.status === 'available' ? `<div class="availability-controls">${availabilityTimePicker(editingDay, 'start', editorValue.start)}${availabilityTimePicker(editingDay, 'end', editorValue.end)}</div>` : ''}</section>` : '';
  const tiles = (copySource ? remaining : days).map(day => {
    const label = day[0].toUpperCase() + day.slice(1);
    const value = card.availability?.[day];
    const complete = availabilityDayComplete(value);
    const state = value?.status === 'unavailable' ? 'unavailable' : complete ? 'available' : value?.status === 'available' ? 'partial' : 'unreviewed';
    const action = copySource ? `data-copy-to="${day}" aria-label="Copy ${sourceName} availability to ${label}"` : `data-edit-day="${day}" aria-label="Edit ${label} availability"`;
    return `<button type="button" class="day-tile is-${state} ${editingDay === day && !copySource ? 'selected' : ''} ${copySource ? 'copy-target-tile' : ''}" ${action}><strong>${label}</strong><span>${availabilitySummary(day)}</span>${copySource ? '<small>Copy here →</small>' : ''}</button>`;
  }).join('');
  return `<div class="page-heading"><span class="eyebrow">02 / 04</span><h1>Weekly availability</h1><p>Set availability for Monday through Saturday.</p></div><div class="availability-progress">${completed} of ${days.length} days complete</div>${copySource ? `<div class="copy-mode-bar"><div><strong>Copying ${sourceName}: ${availabilitySummary(copySource)}</strong><span>${remaining.length ? 'Select destination days below.' : 'All other days copied.'}</span></div><button type="button" id="copy-done">Done copying</button></div>` : ''}${editor}<div class="day-grid">${tiles || (copySource ? '<p class="copy-empty">All other days have been copied.</p>' : '')}</div>`;
}

function interviewPage(stage) {
  const final = stage === 'final';
  const interview = card.interviews[stage];
  const summary = grade(interview.answers);
  return `<div class="page-heading"><span class="eyebrow">${final ? '04' : '03'} / 04</span><h1>${final ? 'Final interview' : 'Face to face interview'}</h1><p>Record notes and grade each competency. The overall grade updates automatically.</p></div><div class="panel interview-panel"><div class="interview-top"><div class="interview-fields"><div>${input('Interview date', `interviews.${stage}.date`, interview.date, 'date')}</div><div>${input('Interviewer', `interviews.${stage}.interviewer`, interview.interviewer)}</div><div>${select('Recommendation', `interviews.${stage}.recommendation`, interview.recommendation, ['Hire', 'Do not hire', 'Need to discuss further'])}</div></div><div class="grade-card"><span>Overall grade</span><strong id="grade-letter">${summary.letter || '—'}</strong><small id="grade-detail">${summary.count ? `${summary.average} / 4 · ${summary.count} of 5 scored` : 'Score competencies below'}</small></div></div><div class="interview-comments">${area('Interview notes', `interviews.${stage}.comments`, interview.comments)}</div></div><div class="section-title"><h2>Core team member competencies</h2><span>A highest · F lowest</span></div><div class="competency-list">${keys.map((key, i) => { const answer = interview.answers[key] || {}; return `<div class="competency"><div class="competency-title"><span>${String(i + 1).padStart(2, '0')}</span><h3>${names[i]}</h3></div><div class="competency-score">${scoreSelect(`interviews.${stage}.answers.${key}.score`, answer.score, names[i])}</div><div class="competency-notes">${area('Evidence / notes', `interviews.${stage}.answers.${key}.comments`, answer.comments)}</div></div>`; }).join('')}</div>`;
}

function bindAvailability() {
  root.querySelector('#close-day-editor')?.addEventListener('click', () => { editingDay = ''; render(); });
  root.querySelector('#copy-from-editor')?.addEventListener('click', () => {
    if (!availabilityDayComplete(card.availability?.[editingDay])) return;
    copySource = editingDay;
    editingDay = '';
    copiedDays.clear();
    render();
  });
  root.querySelector('#copy-done')?.addEventListener('click', () => { copySource = ''; copiedDays.clear(); render(); });
  root.querySelectorAll('[data-edit-day]').forEach(button => button.onclick = () => {
    editingDay = button.dataset.editDay;
    render();
    root.querySelector('#day-editor')?.scrollIntoView({block:'start'});
  });
  root.querySelectorAll('[data-day-status]').forEach(element => element.onchange = () => {
    const day = element.dataset.dayStatus;
    const status = element.value;
    card.availability[day] = {status, start:'', end:''};
    card.last_section = 'availability';
    changed(`availability.${day}`); changed('last_section');
    render();
    if (status === 'available') root.querySelector(`[data-clock="${day}.start"]`)?.focus();
  });
  root.querySelectorAll('[data-clock], [data-period]').forEach(element => element.onchange = () => {
    const [day, edge] = (element.dataset.clock || element.dataset.period).split('.');
    const clock = root.querySelector(`[data-clock="${day}.${edge}"]`).value;
    const period = root.querySelector(`[data-period="${day}.${edge}"]`).value;
    if (!clock || !period) {
      if (card.availability[day][edge]) {
        card.availability[day][edge] = '';
        changed(`availability.${day}.${edge}`);
        syncSectionProgress();
      }
      if (clock && !period) root.querySelector(`[data-period="${day}.${edge}"]`).focus();
      return;
    }
    const [hour, minute] = clock.split(':').map(Number);
    const hour24 = hour % 12 + (period === 'PM' ? 12 : 0);
    card.availability[day][edge] = `${String(hour24).padStart(2, '0')}:${String(minute).padStart(2, '0')}`;
    card.last_section = 'availability';
    changed(`availability.${day}.${edge}`); changed('last_section');
    render();
  });
  root.querySelectorAll('[data-copy-to]').forEach(button => button.onclick = () => {
    const day = button.dataset.copyTo;
    card.availability[day] = {...card.availability[copySource]};
    copiedDays.add(day);
    card.last_section = 'availability';
    changed(`availability.${day}`); changed('last_section');
    render();
    (root.querySelector('[data-copy-to]') || root.querySelector('#copy-done'))?.focus();
  });
}

function chrome() { return `<header class="topbar">${account ? '<button type="button" id="menu-toggle" class="menu-toggle" aria-label="Open menu" aria-expanded="false" aria-controls="app-sidebar"><span></span><span></span><span></span></button>' : ''}<div class="brand"><span class="brand-mark" aria-hidden="true"><svg viewBox="0 0 40 40" fill="none"><rect x="8" y="5" width="24" height="30" rx="4" stroke="currentColor" stroke-width="2.4"/><path d="M13 13h8M13 19h6M13 25l3.5 3.5L27 18" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/></svg></span><span class="brand-copy"><strong>Scoreable</strong><span>Team member scorecards</span></span></div></header>`; }
function appFrame(content) { return `${chrome()}<div class="app-shell"><button type="button" class="nav-scrim" id="nav-scrim" aria-label="Close menu" hidden></button><aside class="app-sidebar" id="app-sidebar"><nav aria-label="Main navigation"><span class="sidebar-label">WORKSPACE</span><button type="button" data-view="scorecards" class="side-link ${view === 'scorecards' ? 'active' : ''}" ${view === 'scorecards' ? 'aria-current="page"' : ''}><span aria-hidden="true">▤</span>Scorecards</button>${account.role === 'admin' ? `<button type="button" data-view="team" class="side-link ${view === 'team' ? 'active' : ''}" ${view === 'team' ? 'aria-current="page"' : ''}><span aria-hidden="true">👥</span>Team accounts</button>` : ''}</nav><div class="sidebar-footer"><span class="account-name">${esc(account.username)} <small>${esc(account.role)}</small></span><button type="button" id="logout" class="logout-button">Log out</button></div></aside><div class="app-main">${content}</div></div>`; }
function bindShell() {
  const toggle = root.querySelector('#menu-toggle'), sidebar = root.querySelector('#app-sidebar'), scrim = root.querySelector('#nav-scrim');
  const close = () => { sidebar.classList.remove('open'); scrim.hidden = true; toggle.setAttribute('aria-expanded', 'false'); toggle.setAttribute('aria-label', 'Open menu'); };
  toggle.onclick = () => { const open = !sidebar.classList.contains('open'); sidebar.classList.toggle('open', open); scrim.hidden = !open; toggle.setAttribute('aria-expanded', String(open)); toggle.setAttribute('aria-label', open ? 'Close menu' : 'Open menu'); };
  scrim.onclick = close;
  root.querySelectorAll('[data-view]').forEach(button => button.onclick = async () => { close(); if (card) await saveCard(); card = null; cardId = null; deleteMode = false; view = button.dataset.view; window.location.hash = view === 'team' ? '#/team' : '#/scorecards'; if (view === 'scorecards') queue = await jsonResponse(await api('/api/scorecards')); else users = await jsonResponse(await api('/api/users')); render(); window.scrollTo(0, 0); });
  bindLogout();
}
const stageClass = value => ({'New':'new','Awaiting face to face':'face','Awaiting final interview':'final','Ready to export':'ready'}[value] || 'new');
const queueStageLabel = value => value === 'Ready to export' ? 'Completed' : value;
function queueRow(item) {
  const completed = item.stage === 'Ready to export';
  const name = item.name || 'New candidate';
  const details = `<span class="queue-name">${esc(name)}</span><span class="badge ${stageClass(item.stage)}">${esc(queueStageLabel(item.stage))}</span><span class="queue-meta">${item.missing_count} ${item.missing_count === 1 ? 'item' : 'items'} remaining</span>`;
  if (deleteMode) return `<div class="queue-row stage-${stageClass(item.stage)} delete-row"><div class="queue-details">${details}</div><button type="button" class="queue-delete danger-button" data-delete-card="${item.id}" aria-label="Delete ${esc(name)} scorecard">Delete</button></div>`;
  return `<div class="queue-row stage-${stageClass(item.stage)}"><button type="button" class="queue-open" data-id="${item.id}" aria-label="Open ${esc(name)} scorecard">${details}</button>${completed ? `<button type="button" class="queue-export primary" data-export-id="${item.id}" aria-label="Export ${esc(name)} as PDF">Export PDF</button>` : ''}</div>`;
}
function confirmDeleteScorecard(item) {
  const name = item.name || 'New candidate';
  showDialog(`<h2>Delete ${esc(name)}’s scorecard?</h2><p>This permanently removes the scorecard from the shared queue. It cannot be recovered.</p><div class="dialog-actions"><button type="button" id="cancel-card-delete">Cancel</button><button type="button" id="confirm-card-delete" class="danger-primary">Delete scorecard</button></div>`);
  root.querySelector('#cancel-card-delete').onclick = closeDialog;
  root.querySelector('#confirm-card-delete').onclick = async event => {
    const button = event.currentTarget;
    button.disabled = true;
    try {
      await jsonResponse(await api(`/api/scorecards/${item.id}`, {method:'DELETE', body:JSON.stringify({revision:item.revision})}));
      closeDialog();
      queue = queue.filter(card => card.id !== item.id);
      if (!queue.length) deleteMode = false;
      render();
      status(`${name}’s scorecard was deleted.`);
    } catch (cause) {
      closeDialog();
      try { queue = await jsonResponse(await api('/api/scorecards')); render(); } catch {}
      status(cause.message, true);
    }
  };
}
function teamAccountRow(user) {
  return `<div class="user-row"><div class="user-identity"><strong>${esc(user.username)}</strong><span>${user.role === 'admin' ? 'Administrator' : 'Team member'}</span></div>${user.role === 'admin' ? `<span class="user-managed">Managed at startup</span>` : `<div class="user-actions"><button type="button" data-reset-user="${user.id}">Reset password</button><button type="button" class="danger-button" data-delete-user="${user.id}">Delete account</button></div>`}</div>`;
}
function showCredentials(username, password, isReset = false) {
  showDialog(`<h2>${isReset ? 'New password ready' : 'Account created'}</h2><p>${isReset ? 'Existing sessions have ended.' : 'Give these sign-in details to your teammate.'} Copy the password now; it is only shown here.</p><div class="credential-list"><div class="credential-field"><label for="new-username">Username</label><div><input id="new-username" value="${esc(username)}" readonly><button type="button" data-copy="new-username" aria-label="Copy username">Copy</button></div></div><div class="credential-field"><label for="new-password">Password</label><div><textarea id="new-password" rows="3" readonly>${esc(password)}</textarea><button type="button" data-copy="new-password" aria-label="Copy password">Copy</button></div></div></div><div class="dialog-actions"><button type="button" id="credentials-done" class="primary">Done</button></div>`);
  root.querySelector('#credentials-done').onclick = closeDialog;
  root.querySelectorAll('[data-copy]').forEach(button => button.onclick = async () => {
    const field = root.querySelector(`#${button.dataset.copy}`);
    try { await navigator.clipboard.writeText(field.value); button.textContent = 'Copied'; }
    catch { field.focus(); field.select(); status('Select the highlighted text to copy it.', true); }
  });
}
function bindTeamControls() {
  root.querySelectorAll('[data-reset-user]').forEach(button => button.onclick = () => {
    const user = users.find(item => item.id === Number(button.dataset.resetUser));
    if (!user) return;
    showDialog(`<h2>Reset ${esc(user.username)}’s password?</h2><p>A new 64 character password will be generated. Their current sessions will end immediately.</p><div class="dialog-actions"><button type="button" id="cancel-account-action">Cancel</button><button type="button" id="confirm-reset-password" class="primary">Generate new password</button></div>`);
    root.querySelector('#cancel-account-action').onclick = closeDialog;
    root.querySelector('#confirm-reset-password').onclick = async event => {
      const submit = event.currentTarget;
      submit.disabled = true;
      try {
        const data = await jsonResponse(await api(`/api/users/${user.id}/password`, {method:'PUT'}));
        showCredentials(user.username, data.password, true);
      } catch (cause) { status(cause.message, true); submit.disabled = false; }
    };
  });
  root.querySelectorAll('[data-delete-user]').forEach(button => button.onclick = () => {
    const user = users.find(item => item.id === Number(button.dataset.deleteUser));
    if (!user) return;
    showDialog(`<h2>Delete ${esc(user.username)}?</h2><p>This removes their account and ends their sessions. Shared scorecards will stay in the queue.</p><div class="dialog-actions"><button type="button" id="cancel-account-action">Cancel</button><button type="button" id="confirm-delete-user" class="danger-primary">Delete account</button></div>`);
    root.querySelector('#cancel-account-action').onclick = closeDialog;
    root.querySelector('#confirm-delete-user').onclick = async event => {
      const submit = event.currentTarget;
      submit.disabled = true;
      try {
        await jsonResponse(await api(`/api/users/${user.id}`, {method:'DELETE'}));
        users = await jsonResponse(await api('/api/users'));
        render();
        status(`${user.username}’s account was deleted.`);
      } catch (cause) { status(cause.message, true); submit.disabled = false; }
    };
  });
}
function readyToExport() { return stage === 'Ready to export' && missing.length === 0 && dirty.size === 0 && !saving; }
function syncExportState() { const next=root.querySelector('#next'); if (next && page==='final') next.textContent=readyToExport() ? 'Return to queue to export' : 'Review missing items'; }
function render() {
  if (!account) {
    root.innerHTML = `${chrome()}<main class="welcome"><div class="login-card"><span class="eyebrow">SCOREABLE ACCESS</span><h1>Sign in</h1><form id="login-form" class="auth-form"><label>Username<input name="username" type="text" autocomplete="username" required></label><label>Password<input name="password" type="password" autocomplete="current-password" required></label><button class="primary">Sign in <span aria-hidden="true">→</span></button></form></div></main><p id="message" role="status" class="status ${error ? 'error' : 'success'}">${esc(message)}</p>`;
    root.querySelector('#login-form').onsubmit = async event => { event.preventDefault(); const form = event.currentTarget; try { await jsonResponse(await api('/api/login',{method:'POST',body:JSON.stringify({username:form.elements.namedItem('username').value,password:form.elements.namedItem('password').value})})); await bootstrap(); } catch (cause) { status(cause.message,true); } };
    return;
  }
  if (!card) {
    if (view === 'team' && account.role === 'admin') {
      root.innerHTML = appFrame(`<main class="queue team-page"><div class="page-heading"><span class="eyebrow">ADMINISTRATION</span><h1>Team accounts</h1><p>Give teammates access to the shared scorecard queue.</p></div><section class="panel"><div class="admin-heading"><div><h2>People with access</h2><p>Everyone here can open and edit scorecards.</p></div><span class="admin-count">${users.length} ${users.length === 1 ? 'account' : 'accounts'}</span></div><div class="user-list">${users.map(teamAccountRow).join('')}</div></section><section class="panel create-user"><span class="eyebrow">INVITE A TEAMMATE</span><h2>Add an account</h2><p class="create-user-note">We’ll generate an unused username and a secure password.</p><button type="button" id="create-user" class="primary">Create account</button></section></main><div id="export-dialog"></div><p id="message" role="status" class="status ${error ? 'error' : 'success'}">${esc(message)}</p>`);
      root.querySelector('#create-user').onclick = async event => { const button=event.currentTarget; button.disabled=true; try { const data=await jsonResponse(await api('/api/users',{method:'POST'})); users.push({id:data.id,username:data.username,role:'user'}); users.sort((a,b)=>a.username.localeCompare(b.username)); render(); showCredentials(data.username,data.password); } catch(cause){status(cause.message,true); button.disabled=false} };
      bindTeamControls();
    } else {
      root.innerHTML = appFrame(`<main class="queue"><div class="queue-heading"><div><span class="eyebrow">TEAM WORKSPACE</span><h1>Scorecard queue</h1><p>Open a scorecard to continue where the team left off.</p>${deleteMode ? '' : `<button type="button" id="new-card" class="primary new-card">+ New scorecard</button>`}</div><div class="queue-count"><strong>${queue.length}</strong><span>Active scorecards</span></div></div><div class="queue-section-heading"><h2>Candidates</h2>${queue.length ? `<button type="button" id="toggle-delete-mode" class="${deleteMode ? 'danger-button active' : ''}" aria-pressed="${deleteMode}">${deleteMode ? 'Done deleting' : 'Delete mode'}</button>` : ''}</div>${deleteMode ? `<p class="delete-mode-note">Choose a scorecard to remove from the queue.</p>` : ''}<div class="queue-list">${queue.length ? queue.map(queueRow).join('') : `<div class="empty-queue"><strong>Your queue is clear</strong><span>Create a scorecard to start with candidate details.</span></div>`}</div></main><div id="export-dialog"></div><p id="message" role="status" class="status ${error ? 'error' : 'success'}">${esc(message)}</p>`);
      if (!deleteMode) root.querySelector('#new-card').onclick = async () => { try { const data=await jsonResponse(await api('/api/scorecards',{method:'POST',body:'{}'})); cardFromPayload(data); page='candidate'; render(); } catch(cause){status(cause.message,true)} };
      root.querySelector('#toggle-delete-mode')?.addEventListener('click', () => { deleteMode = !deleteMode; render(); });
      if (!deleteMode) root.querySelectorAll('.queue-row').forEach(row => row.onclick = event => { if (!event.target.closest('[data-export-id]')) openCard(Number(row.querySelector('[data-id]').dataset.id)); });
      root.querySelectorAll('[data-delete-card]').forEach(button => button.onclick = () => { const item=queue.find(card => card.id === Number(button.dataset.deleteCard)); if (item) confirmDeleteScorecard(item); });
      root.querySelectorAll('[data-export-id]').forEach(button => button.onclick = () => exportPDF(Number(button.dataset.exportId)));
    }
    bindShell(); return;
  }
  root.innerHTML = appFrame(`<main class="workspace"><nav class="page-nav" aria-label="Scorecard sections"><div class="section-candidate"><span class="sidebar-label">CURRENT CANDIDATE</span><strong id="scorecard-name">${esc(card.candidate_name || 'New candidate')}</strong></div><div class="section-links">${pages.map(([key, label], i) => `<button type="button" data-page="${key}" class="${key === page ? 'active' : ''}" ${key === page ? 'aria-current="step"' : ''}><span class="section-number">${String(i + 1).padStart(2, '0')}</span><span class="section-label">${label}</span><small class="section-count"></small></button>`).join('')}</div></nav><div class="page-content">${page === 'candidate' ? candidatePage() : page === 'availability' ? availabilityPage() : interviewPage(page)}<div class="page-bottom"><span>Changes save to the shared queue automatically.</span><button type="button" id="next">${page === 'final' ? (readyToExport() ? 'Return to queue to export' : 'Review missing items') : `Continue to ${pages[pages.findIndex(([key]) => key === page) + 1][1]}`}</button></div></div></main><div id="export-dialog"></div><p id="message" role="status" class="status ${error ? 'error' : 'success'}">${esc(message)}</p>`);
  syncSectionProgress();
  root.querySelectorAll('[data-page]').forEach(button => button.onclick = () => setPage(button.dataset.page));
  root.querySelector('#next').onclick = () => page === 'final' ? (readyToExport() ? backQueue() : reviewMissing()) : setPage(pages[pages.findIndex(([key]) => key === page) + 1][0]);
  root.querySelectorAll('[data-path]').forEach(element => element.addEventListener('input', () => {
    let target = card;
    const path = element.dataset.path.split('.');
    if (element.hasAttribute('data-phone')) element.value = element.value.replace(/\D/g, '').slice(0, element.maxLength);
    for (const key of path.slice(0, -1)) target = target[key] ??= {};
    target[path.at(-1)] = element.value;
    if (page === 'candidate') {
      card.candidate_name = [card.first_name, card.last_name].filter(Boolean).join(' ').trim();
      root.querySelector('#scorecard-name').textContent = card.candidate_name || 'New candidate';
      changed('candidate_name');
      if (element.hasAttribute('data-phone')) {
        const area = card.phone_area || '', prefix = card.phone_prefix || '', line = card.phone_line || '';
        card.phone = area.length === 3 && prefix.length === 3 && line.length === 4 ? `(${area}) ${prefix}-${line}` : [area, prefix, line].filter(Boolean).join('-');
        changed('phone');
      }
    }
    card.last_section = page; changed(element.dataset.path); changed('last_section');
    if (element.hasAttribute('data-phone') && element.value.length === element.maxLength) {
      const next = {phone_area:'phone_prefix', phone_prefix:'phone_line'}[element.dataset.path];
      if (next) root.querySelector(`[data-path="${next}"]`).focus();
    }
    if (element.dataset.path.endsWith('.score')) {
      const interview = card.interviews[page]; const summary = grade(interview.answers);
      interview.overall_score = summary.letter;
      root.querySelector('#grade-letter').textContent = summary.letter || '—';
      root.querySelector('#grade-detail').textContent = summary.count ? `${summary.average} / 4 · ${summary.count} of 5 scored` : 'Score competencies below';
    }
  }));
  if (page === 'availability') bindAvailability();
  bindShell();
}
function bindLogout() { root.querySelector('#logout').onclick = async () => { try { if (card) await saveCard(); await api('/api/logout',{method:'POST',body:'{}'}); account=null; csrf=''; card=null; queue=[]; view='scorecards'; window.location.hash=''; render(); } catch(cause){status(cause.message,true)} }; }
async function openCard(id) { try { cardFromPayload(await jsonResponse(await api(`/api/scorecards/${id}`))); page=resumePage(); render(); window.scrollTo(0,0); } catch(cause){status(cause.message,true)} }
async function backQueue() { try { await saveCard(); card=null; cardId=null; queue=await jsonResponse(await api('/api/scorecards')); render(); window.scrollTo(0,0); } catch(cause){status(cause.message,true)} }
function showMissing(items) {
  showDialog(`<h2>Complete this scorecard first</h2><p>Fill in these items before exporting the PDF:</p><ul class="missing-list">${items.map(item=>`<li>${esc(item)}</li>`).join('')}</ul><button type="button" id="close-dialog">Close</button>`);
  root.querySelector('#close-dialog').onclick=closeDialog;
}
async function reviewMissing() {
  try {
    await saveCard();
    const latest=await jsonResponse(await api(`/api/scorecards/${cardId}`));
    stage=latest.stage; missing=latest.missing || [];
    syncExportState();
    if (missing.length) showMissing(missing);
    else status('The scorecard is complete. Return to the queue to export it.');
  } catch(cause) { status(cause.message,true); }
}
async function exportPDF(id) {
  try {
    const latest = await jsonResponse(await api(`/api/scorecards/${id}`));
    if (latest.missing?.length) { showMissing(latest.missing); return; }
    const response = await api(`/api/scorecards/${id}/export`,{method:'POST',body:'{}'});
    if (!response.ok) {const data=await response.json();throw Error(data.error||'Export failed.');}
    exportToken=response.headers.get('X-Export-Token');
    const blob=await response.blob(), url=URL.createObjectURL(blob), link=document.createElement('a');
    link.href=url; link.download=(response.headers.get('Content-Disposition')?.match(/filename="([^"]+)"/)||[])[1]||'scorecard.pdf'; document.body.append(link); link.click(); link.remove(); setTimeout(()=>URL.revokeObjectURL(url),60000);
    showDialog(`<h2>Confirm your PDF download</h2><p>Check that <strong>${esc(link.download)}</strong> is saved and opens correctly. Confirming will permanently delete this candidate and scorecard from Scoreable.</p><div class="dialog-actions"><button type="button" id="keep-card">Keep scorecard</button><button type="button" id="confirm-export" class="primary">I have the PDF — delete scorecard</button></div>`);
    root.querySelector('#keep-card').onclick=closeDialog;
    root.querySelector('#confirm-export').onclick=async()=>{ try {await jsonResponse(await api(`/api/scorecards/${id}/confirm-export`,{method:'POST',body:JSON.stringify({token:exportToken})})); exportToken=''; closeDialog(); queue=await jsonResponse(await api('/api/scorecards')); render(); status('Export confirmed. The scorecard was deleted.');}catch(cause){status(cause.message,true)} };
  } catch(cause){status(cause.message,true)}
}
function showDialog(html) {root.querySelector('#export-dialog').innerHTML=`<div class="dialog-backdrop"><section class="dialog panel" role="dialog" aria-modal="true">${html}</section></div>`;}
function closeDialog(){root.querySelector('#export-dialog').innerHTML='';}
async function bootstrap(){try{account=await jsonResponse(await api('/api/me'));csrf=account.csrf;queue=await jsonResponse(await api('/api/scorecards'));if(account.role==='admin')users=await jsonResponse(await api('/api/users'));if(account.role!=='admin' && view==='team')view='scorecards';render();}catch{account=null;csrf='';render();}}
window.addEventListener('hashchange', async () => { if (!account) return; const next = window.location.hash === '#/team' && account.role === 'admin' ? 'team' : 'scorecards'; if (next === view && !card) return; try { if (card) await saveCard(); card=null; cardId=null; view=next; if (view === 'team') users=await jsonResponse(await api('/api/users')); else queue=await jsonResponse(await api('/api/scorecards')); render(); } catch(cause) { status(cause.message,true); } });
setInterval(async()=>{if(!account)return;try{if(card){if(dirty.size||saving||root.querySelector('#export-dialog')?.innerHTML)return;const latest=await jsonResponse(await api(`/api/scorecards/${cardId}`));if(latest.revision!==revision){cardFromPayload(latest);render();status('Updated with a teammate’s changes.');}}else{if(root.querySelector('#export-dialog')?.innerHTML)return;const next=await jsonResponse(await api('/api/scorecards'));if(JSON.stringify(next)!==JSON.stringify(queue)){queue=next;if(view==='scorecards')render();}}}catch{}},15000);
bootstrap();
