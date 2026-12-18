const root = document.querySelector('#app');
const keys = ['values_others', 'teamwork', 'excellence', 'brand_ambassador', 'growth_mindset'];
const names = ['Values Others', 'Teamwork', 'Excellence (Do Your Best)', 'Brand Ambassador', 'Growth Mindset'];
const days = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'];
const pages = [['candidate', 'Candidate'], ['availability', 'Availability'], ['face_to_face', 'Face to face'], ['final', 'Final interview']];
const points = {A: 4, B: 3, C: 2, D: 1, F: 0};
const today = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };
const esc = value => String(value ?? '').replace(/[&<>"']/g, char => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[char]));
const input = (label, path, value = '', type = 'text', extra = '') => `<label for="${path}">${label}</label><input id="${path}" data-path="${path}" type="${type}" value="${esc(value)}" ${extra}>`;
const area = (label, path, value = '', rows = 3) => `<label for="${path}">${label}</label><textarea id="${path}" data-path="${path}" rows="${rows}">${esc(value)}</textarea>`;
const select = (label, path, value, options) => `<label for="${path}">${label}</label><select id="${path}" data-path="${path}"><option value="">Select</option>${options.map(option => `<option value="${esc(option)}" ${option === value ? 'selected' : ''}>${esc(option)}</option>`).join('')}</select>`;
const scoreSelect = (path, value, name) => `<select id="${path}" data-path="${path}" aria-label="Score for ${esc(name)}"><option value="">Grade</option>${['D', 'F'].includes(value) ? `<option value="${value}" selected disabled>Regrade previous score</option>` : ''}${['A', 'B', 'C'].map(option => `<option value="${option}" ${option === value ? 'selected' : ''}>${option}</option>`).join('')}</select>`;
const grade = answers => {
  const values = keys.map(key => points[answers?.[key]?.score]).filter(value => value !== undefined);
  if (!values.length) return {letter: '', average: '', count: 0};
  const average = values.reduce((sum, value) => sum + value, 0) / values.length;
  return {letter: ['F', 'D', 'C', 'B', 'A'][Math.round(average)], average: average.toFixed(1), count: values.length};
};
const interviewItems = (interview, section) => [
  (section === 'face_to_face' ? ['Move to Final Interview', 'Do not Hire'] : ['Hire', 'Do not Hire']).includes(interview.recommendation),
  !!String(interview.comments || '').trim(),
  ...keys.flatMap(key => [Object.hasOwn(points, interview.answers?.[key]?.score), !!String(interview.answers?.[key]?.comments || '').trim()])
];
const interviewComplete = (interview, section) => interviewItems(interview, section).every(Boolean);
const attributionText = (interview, section) => interviewComplete(interview, section) && interview.date && interview.interviewer
  ? `Completed ${interview.date} by ${interview.interviewer}`
  : 'Your name and the completion date will be recorded when this interview is complete.';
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
const availabilityDayComplete = value => value?.status === 'unavailable' || (value?.status === 'available' && validHalfHourTime(value.start) && validHalfHourTime(value.end) && toTimeValue(value.end) > toTimeValue(value.start));
const availabilityReady = values => days.some(day => values?.[day]?.status === 'available' && availabilityDayComplete(values[day])) && days.every(day => availabilityDayComplete(values?.[day]) || !values?.[day]);

let card = null;
let page = 'candidate';
let copySource = '', selectedDay = '';
const listPages = {candidates:{title:'Candidates',state:'active'},completed:{title:'Completed',state:'completed'},passed:{title:'Passed',state:'passed'},graveyard:{title:'Graveyard',state:'graveyard'}};
function viewFromHash() { const name=window.location.hash.slice(2); return ['team', 'settings'].includes(name)||Object.hasOwn(listPages,name)?name:'candidates'; }
let view = viewFromHash();
let selectedCandidateId = null;
let message = '';
let error = false;
let account = null, csrf = '', cardId = null, revision = 0, savedCard = null;
let queue = [], users = [], missing = [], stage = 'New', dirty = new Set(), saveTimer = null, saving = null, exportToken = '';
const clone = value => structuredClone(value);
const valueAt = (obj, path) => path.split('.').reduce((v, key) => v?.[key], obj);
function putAt(obj, path, value) { const parts = path.split('.'); let target = obj; for (const key of parts.slice(0, -1)) target = target[key] ??= {}; target[parts.at(-1)] = value; }
function changed(path) { dirty.add(path); syncExportState(); syncSectionProgress(); clearTimeout(saveTimer); saveTimer = setTimeout(() => saveCard().catch(cause => status(cause.message, true)), 650); }
async function api(path, options = {}) { const response = await fetch(path, {...options, headers: {...(options.body instanceof FormData ? {} : {'Content-Type':'application/json'}), ...(csrf ? {'X-CSRF-Token':csrf} : {}), ...options.headers}}); if (response.status === 401 && path !== '/api/login') { account = null; card = null; status(''); render(); throw Error('Session expired. Please sign in.'); } return response; }
async function jsonResponse(response) { const data = await response.json(); if (!response.ok) throw Error(data.error || 'Request failed.'); return data; }
function cardFromPayload(data) { cardId = data.id; revision = data.revision; card = prepareCard(data.card); savedCard = clone(card); stage = data.stage; missing = data.missing || []; dirty.clear(); copySource = ''; selectedDay = ''; }
async function saveCard() {
  clearTimeout(saveTimer); if (!card || !dirty.size) return;
  if (saving) { await saving; if (dirty.size) return saveCard(); return; }
  const paths = [...dirty], draft = clone(savedCard), base = clone(savedCard), previous = revision; for (const path of paths) putAt(draft,path,valueAt(card,path));
  saving = (async () => {
    let merged = false; let response = await api(`/api/scorecards/${cardId}`, {method:'PUT', body:JSON.stringify({card:draft,revision:previous,timezone_offset:new Date().getTimezoneOffset()})});
    if (response.status === 409) {
      merged = true; const latest = await response.json();
      if (latest.state === 'passed') { dirty.clear(); card = null; cardId = null; queue = await jsonResponse(await api('/api/scorecards')); render(); status('Candidate moved to Passed.'); return; }
      const overlap = paths.filter(path => path !== 'last_section' && JSON.stringify(valueAt(base,path)) !== JSON.stringify(valueAt(latest.card,path)));
      if (overlap.length) { showDialog(`<h2>Shared edit conflict</h2><p>Another person changed ${overlap.length === 1 ? 'the same field' : 'some of the same fields'}. Your edit is still on screen. Reload this scorecard to review the latest saved version.</p><div class="dialog-actions"><button type="button" id="keep-edit">Keep my edit on screen</button><button type="button" id="reload-card" class="primary">Reload saved version</button></div>`); root.querySelector('#keep-edit').onclick=closeDialog; root.querySelector('#reload-card').onclick=async()=>{ closeDialog(); await openCard(cardId); }; throw Error('Shared edit conflict. Review the dialog.'); }
      for (const path of paths) putAt(latest.card,path,valueAt(draft,path));
      response = await api(`/api/scorecards/${cardId}`, {method:'PUT',body:JSON.stringify({card:latest.card,revision:latest.revision,timezone_offset:new Date().getTimezoneOffset()})});
      if (response.status === 409) throw Error('The scorecard changed again. Reload and try saving.');
    }
    const data = await jsonResponse(response); revision = data.revision; savedCard = clone(prepareCard(data.card)); stage = data.stage; missing = data.missing || [];
    for (const path of paths) if (JSON.stringify(valueAt(card,path)) === JSON.stringify(valueAt(draft,path))) dirty.delete(path); if (!dirty.size) card = clone(savedCard); if (merged && !dirty.size) { render(); status('Merged your changes with a teammate’s update.'); }
    if (data.state === 'passed') { card = null; cardId = null; queue = await jsonResponse(await api('/api/scorecards')); render(); status('Candidate moved to Passed.'); }
    updateInterviewAttribution();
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
    if (interview.recommendation === 'Do not hire') interview.recommendation = 'Do not Hire';
    if (stage === 'face_to_face' && interview.recommendation === 'Hire') interview.recommendation = 'Move to Final Interview';
    interview.recommendation = (stage === 'face_to_face' ? ['Move to Final Interview', 'Do not Hire'] : ['Hire', 'Do not Hire']).includes(interview.recommendation) ? interview.recommendation : '';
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
    return {done: availabilityReady(card.availability) ? 1 : 0, total: 1};
  }
  const interview = card.interviews?.[section] || {};
  const items = interviewItems(interview, section);
  return {done: items.filter(Boolean).length, total: items.length};
}
function syncSectionProgress() {
  root.querySelectorAll('.section-links [data-page]').forEach(button => {
    const {done, total} = sectionProgress(button.dataset.page);
    button.querySelector('.section-count').textContent = `${done}/${total}`;
    button.setAttribute('aria-label', `${pages.find(([key]) => key === button.dataset.page)[1]}, ${done} of ${total} items complete`);
  });
}
function updateInterviewAttribution() {
  if (!card || !['face_to_face', 'final'].includes(page)) return;
  const summary = root.querySelector('#interview-attribution');
  if (summary) summary.textContent = attributionText(card.interviews[page], page);
}

function sectionHasData(section) {
  if (section === 'candidate') return !![card.candidate_name, card.phone, card.location, card.pay_band, card.pay_rate].some(Boolean);
  if (section === 'availability') return days.some(day => Object.hasOwn(card.availability || {}, day));
  const interview = card.interviews?.[section] || {};
  return !![interview.recommendation, interview.comments, ...keys.flatMap(key => [interview.answers?.[key]?.score, interview.answers?.[key]?.comments])].some(Boolean);
}

function firstEmpty() {
  for (const path of ['first_name','last_name','phone_area','phone_prefix','phone_line','location','pay_band','pay_rate']) if (!String(valueAt(card, path) || '').trim()) return {page:'candidate', path};
  for (const day of days) { const value=card.availability?.[day]; if (value?.status === 'available') { for (const edge of ['start','end']) if (!validHalfHourTime(value[edge])) return {page:'availability', day, edge}; if (toTimeValue(value.end) <= toTimeValue(value.start)) return {page:'availability', day, edge:'end'}; } }
  if (!availabilityReady(card.availability)) return {page:'availability', day:days[0]};
  for (const stage of ['face_to_face','final']) {
    for (const key of keys) for (const field of ['score','comments']) { const path=`interviews.${stage}.answers.${key}.${field}`; if (!String(valueAt(card,path) || '').trim()) return {page:stage,path}; }
    const notesPath=`interviews.${stage}.comments`; if (!String(valueAt(card,notesPath) || '').trim()) return {page:stage,path:notesPath};
    const recommendationPath=`interviews.${stage}.recommendation`; if (!String(valueAt(card,recommendationPath) || '').trim()) return {page:stage,path:recommendationPath};
  }
  return null;
}
function focusEmpty(target) { if (!target) return; const selector=target.path ? `[data-path="${target.path}"]` : target.edge ? `[data-time="${target.day}.${target.edge}"]` : `[data-day-status="${target.day}"]`; requestAnimationFrame(()=>{ const element=root.querySelector(selector); if (!element) return; element.focus({preventScroll:true}); element.scrollIntoView({block:'center'}); }); }
function resumePage() { return firstEmpty()?.page || card.last_section || 'candidate'; }
function jumpToEmpty() { const target=firstEmpty(); if (!target) { status('All fields are complete.'); return; } if (target.page === 'availability' && target.day) { selectedDay=target.day; copySource=''; } if (target.page !== page) setPage(target.page); else if (target.page === 'availability') render(); focusEmpty(target); }

function setPage(next) {
  if (next !== 'availability') copySource = '';
  status('');
  page = next;
  render();
  window.scrollTo(0, 0);
}

function status(text, isError = false) {
  message = text; error = isError;
  const element = root.querySelector('#message');
  if (element) { element.textContent = text; element.className = `status ${isError ? 'error' : 'success'}`; element.setAttribute('role', isError ? 'alert' : 'status'); } const dialog = root.querySelector('.dialog'); if (dialog && isError) { let note=dialog.querySelector('.dialog-error'); if (!note) { note=document.createElement('p'); note.className='dialog-error error'; dialog.append(note); } note.textContent=text; }
}

function candidatePage() {
  return `<div class="page-heading"><h1>Candidate details</h1></div><div class="panel"><div class="candidate-grid"><div>${input('First name', 'first_name', card.first_name, 'text', 'autocomplete="given-name"')}</div><div>${input('Last name', 'last_name', card.last_name, 'text', 'autocomplete="family-name"')}</div><div class="phone-group"><span id="phone-label" class="field-label">Phone number</span><div class="phone-inputs" role="group" aria-labelledby="phone-label"><label class="sr-only" for="phone_area">Area code</label><input id="phone_area" data-path="phone_area" type="tel" inputmode="numeric" maxlength="3" autocomplete="tel-area-code" data-phone aria-label="Area code" placeholder="000" value="${esc(card.phone_area)}"><label class="sr-only" for="phone_prefix">Next three digits</label><input id="phone_prefix" data-path="phone_prefix" type="tel" inputmode="numeric" maxlength="3" autocomplete="tel-local-prefix" data-phone aria-label="Next three digits" placeholder="000" value="${esc(card.phone_prefix)}"><label class="sr-only" for="phone_line">Last four digits</label><input id="phone_line" data-path="phone_line" type="tel" inputmode="numeric" maxlength="4" autocomplete="tel-local-suffix" data-phone aria-label="Last four digits" placeholder="0000" value="${esc(card.phone_line)}"></div></div><div>${select('Location', 'location', card.location, ['Southroads', 'Utica'])}</div><div>${input('Pay band', 'pay_band', card.pay_band)}</div><div><label for="pay_rate">Pay rate</label><div class="currency"><span aria-hidden="true">$</span><input id="pay_rate" data-path="pay_rate" type="number" min="0" step="0.01" inputmode="decimal" placeholder="0.00" value="${esc(String(card.pay_rate || '').replace(/^\$/, ''))}"><span class="currency-unit">/ hour</span></div></div></div></div>`;
}

function availabilityTimePicker(day, edge, value) {
  if (card.availability?.[day]?.status !== 'available') return '';
  const selected = toTimeValue(value);
  const start = toTimeValue(card.availability[day].start);
  const times = Array.from({length:38}, (_, index) => {
    const slot = index + 10;
    return `${String(Math.floor(slot / 2)).padStart(2, '0')}:${slot % 2 ? '30' : '00'}`;
  });
  const options = times.filter(time => edge === 'start' ? time < '23:30' : start && time > start);
  const legacy = selected && !options.includes(selected) ? `<option value="${selected}" selected disabled>Previous ${displayTime(selected)} — change</option>` : '';
  const disabled = edge === 'end' && !start ? 'disabled' : '';
  return `<div class="availability-time"><select id="${day}-${edge}" data-time="${day}.${edge}" aria-label="${day} ${edge} time" ${disabled}><option value="">${edge === 'start' ? 'Start' : 'End'}</option>${legacy}${options.map(time=>`<option value="${time}" ${time===selected?'selected':''}>${displayTime(time)}</option>`).join('')}</select></div>`;
}
const copyIcon = '<svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true"><rect x="7" y="6" width="10" height="11" fill="none" stroke="currentColor"/><path d="M13 4H4v10" fill="none" stroke="currentColor"/></svg>';
const clearIcon = '<svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true"><path d="M4 6h12M7 6V4h6v2M6 6l1 11h6l1-11M9 9v5m2-5v5" fill="none" stroke="currentColor"/></svg>';
const penIcon = '<svg viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m12.5 4.5 3 3M3.5 16.5l3.5-.7 9-9a2.1 2.1 0 0 0-3-3l-9 9-.5 3.7Z"/></svg>';
function availabilityPage() {
  if (!selectedDay) selectedDay='monday';
  const rows = days.map(day => {
    const value = card.availability?.[day] || {};
    const label = day[0].toUpperCase()+day.slice(1);
    const summary = value.status==='available' ? (availabilityDayComplete(value) ? `${displayTime(value.start)}–${displayTime(value.end)}` : 'Available · set times') : value.status==='unavailable' ? 'Off' : 'Set day';
    const copySummary = value.status==='available' && availabilityDayComplete(value) ? `${displayTime(value.start).replace(':00 ', ' ')}–${displayTime(value.end).replace(':00 ', ' ')}` : summary;
    const editing = !copySource && selectedDay===day;
    const details = editing ? value.status==='available' ? `${availabilityTimePicker(day,'start',value.start)}${availabilityTimePicker(day,'end',value.end)}` : '<span class="availability-summary">Off</span>' : copySource && copySource!==day ? `<div class="availability-copy-target"><span class="availability-summary" aria-live="polite">${copySummary}</span><button type="button" class="paste-day" data-paste-day="${day}" aria-label="Paste ${copySource} availability to ${label}" title="Paste copied availability">${penIcon}</button></div>` : copySource ? `<span class="availability-summary">${copySummary}</span>` : `<button type="button" class="availability-summary" data-select-day="${day}" aria-label="Edit ${label} availability: ${summary}">${summary}</button>`;
    return `<div class="availability-row ${editing?'selected':''} ${copySource===day?'copy-source':''} ${copySource?'copy-mode':''} ${editing && value.status==='available'?'editing-times':''}" data-day-row="${day}"><strong>${label}</strong>${details}</div>`;
  }).join('');
  const selected=card.availability?.[selectedDay] || {};
  const statusControls=copySource ? '<button type="button" id="copy-done" class="copy-done">Done copying</button>' : `<div class="availability-status" role="radiogroup" aria-label="${selectedDay} availability"><label><input type="radio" name="day-status" data-day-status="${selectedDay}" value="available" ${selected.status==='available'?'checked':''}>Available</label><label><input type="radio" name="day-status" data-day-status="${selectedDay}" value="unavailable" ${selected.status!=='available'?'checked':''}>Off</label></div>`;
  return `<div class="page-heading availability-heading"><h1>Availability</h1>${statusControls}</div><div class="availability-table"><div class="availability-head"><span>Day</span><span>Start</span><span>End</span></div>${rows}</div>`;
}
function selectAvailabilityDay(day) {
  selectedDay=day;
  const toolbar=root.querySelector('#availability-toolbar');
  if (!toolbar) return;
  const label=day[0].toUpperCase()+day.slice(1);
  toolbar.hidden=false;
  if (copySource) {
    toolbar.innerHTML=`<strong>Copying ${copySource[0].toUpperCase()+copySource.slice(1)}</strong>`;
    return;
  }
  toolbar.innerHTML=`<strong>${label}</strong><button type="button" id="copy-selected" aria-label="Copy ${label}" title="Copy ${label}" ${availabilityDayComplete(card.availability?.[day])?'':'disabled'}>${copyIcon}<span>Copy</span></button><button type="button" id="clear-selected" aria-label="Clear ${label}" title="Clear ${label}">${clearIcon}<span>Clear</span></button>`;
  root.querySelector('#copy-selected').onclick=()=>{copySource=day;render();};
  root.querySelector('#clear-selected').onclick=()=>{
    card.availability[day]={status:'unavailable',start:'',end:''};
    if (copySource===day) copySource='';
    card.last_section='availability';changed(`availability.${day}`);changed('last_section');render();
  };
}

function interviewPage(stage) {
  const final = stage === 'final';
  const interview = card.interviews[stage];
  return `<div class="page-heading"><h1>${final ? 'Final interview' : 'Face to face interview'}</h1></div><div class="panel interview-panel"><div class="interview-fields"><p id="interview-attribution">${esc(attributionText(interview, stage))}</p></div><div class="competency-list">${keys.map((key, i) => { const answer = interview.answers[key] || {}; return `<div class="competency"><div class="competency-title"><span>${String(i + 1).padStart(2, '0')}</span><h3>${names[i]}</h3></div><div class="competency-score">${scoreSelect(`interviews.${stage}.answers.${key}.score`, answer.score, names[i])}</div><div class="competency-notes">${area('Notes', `interviews.${stage}.answers.${key}.comments`, answer.comments, 1)}</div></div>`; }).join('')}</div><div class="interview-comments">${area('Interview notes', `interviews.${stage}.comments`, interview.comments)}</div><div class="interview-recommendation"><div>${select('Recommendation', `interviews.${stage}.recommendation`, interview.recommendation, (final ? ['Hire', 'Do not Hire'] : ['Move to Final Interview', 'Do not Hire']))}</div></div></div>`;
}

function sizeCompetencyNote(element) {
  element.style.height = '44px';
  element.style.height = `${Math.max(44, element.scrollHeight)}px`;
}

function bindAvailability() {
  if (selectedDay) selectAvailabilityDay(selectedDay);
  root.querySelector('#copy-done')?.addEventListener('click',()=>{copySource='';render();});
  root.querySelectorAll('[data-day-row]').forEach(row=>row.onclick=event=>{
    if (copySource || row.dataset.dayRow===selectedDay || event.target.closest('button, select')) return;
    selectedDay=row.dataset.dayRow;render();root.querySelector(`[data-day-status="${selectedDay}"]`)?.focus();
  });
  root.querySelectorAll('[data-select-day]').forEach(button=>button.onclick=()=>{selectedDay=button.dataset.selectDay;render();root.querySelector(`[data-day-status="${selectedDay}"]`)?.focus();});
  root.querySelectorAll('[data-day-status]').forEach(element=>element.onchange=()=>{
    const day=element.dataset.dayStatus, previous=card.availability?.[day] || {};
    selectedDay=day;
    if (element.value==='unavailable') card.availability[day]={status:'unavailable',start:'',end:''};
    else card.availability[day]={status:'available',start:previous.start||'',end:previous.end||''};
    card.last_section='availability'; changed(`availability.${day}`);changed('last_section');render();
    if (element.value==='available') root.querySelector(`[data-time="${day}.start"]`)?.focus();
  });
  root.querySelectorAll('[data-time]').forEach(element=>element.onchange=()=>{
    const [day,edge]=element.dataset.time.split('.'); selectedDay=day;
    card.availability[day][edge]=element.value;
    if (edge==='start' && card.availability[day].end && card.availability[day].end<=element.value) card.availability[day].end='';
    card.last_section='availability';changed(`availability.${day}`);changed('last_section');
    if (edge==='start') { render(); root.querySelector(`[data-time="${day}.end"]`)?.focus(); }
    else { render(); }
  });
  root.querySelectorAll('[data-paste-day]').forEach(button=>button.onclick=()=>{
    const day=button.dataset.pasteDay;selectedDay=day;card.availability[day]={...card.availability[copySource]};
    card.last_section='availability';changed(`availability.${day}`);changed('last_section');render();
  });
}

function chrome() { return `<header class="site-header ${card ? 'has-candidate' : ''}"><div class="header-inner"><div class="header-brand"><strong>Scoreable</strong>${card ? `<span aria-hidden="true">–</span><span id="scorecard-name">${esc(card.candidate_name || 'New candidate')}</span>` : ''}</div>${account ? `<div class="header-mobile-actions"><button type="button" id="menu-toggle" aria-label="Open menu" aria-controls="site-nav" aria-expanded="false">Menu</button></div>` : ''}</div></header>`; }
function appFrame(content) {
  return `${chrome()}<div class="app-shell"><button type="button" id="nav-scrim" class="nav-scrim" aria-label="Close navigation" hidden></button><nav class="site-nav" id="site-nav" aria-label="Main navigation">${Object.entries(listPages).map(([key,entry])=>`<button type="button" data-view="${key}" ${view===key?'aria-current="page"':''}>${entry.title}</button>`).join('')}${account.role==='admin'?`<button type="button" data-view="team" ${view==='team'?'aria-current="page"':''}>Team accounts</button>`:''}<button type="button" data-view="settings" ${view==='settings'?'aria-current="page"':''}>Settings</button><button type="button" id="logout">Log out</button></nav><div class="app-main">${content}</div></div>`;
}
function bindShell() {
  const menu=root.querySelector('#menu-toggle'), nav=root.querySelector('#site-nav'), scrim=root.querySelector('#nav-scrim');
  if (menu && nav && scrim) {
    const setMenuOpen=open=>{menu.setAttribute('aria-expanded',String(open));menu.setAttribute('aria-label',open?'Close menu':'Open menu');menu.textContent=open?'Close':'Menu';nav.classList.toggle('open',open);scrim.hidden=!open;};
    menu.onclick=()=>setMenuOpen(menu.getAttribute('aria-expanded')!=='true');
    scrim.onclick=()=>{setMenuOpen(false);menu.focus();};
    root.onkeydown=event=>{if(event.key==='Escape' && nav.classList.contains('open')){setMenuOpen(false);menu.focus();}};
  }
  root.querySelectorAll('[data-view]').forEach(button => button.onclick = async () => {
    if (card) await saveCard();
    card = null; cardId = null; selectedCandidateId = null; view = button.dataset.view; status('');
    window.location.hash = `#/${view}`;
    if (view === 'team') users = await jsonResponse(await api('/api/users'));
    else if (view !== 'settings') queue = await jsonResponse(await api('/api/scorecards'));
    render(); window.scrollTo(0, 0);
  });
  bindLogout();
}
const stageClass = value => ({'New':'new','Awaiting face to face':'face','Awaiting final interview':'final','Ready to export':'ready'}[value] || 'new');
const queueStageLabel = value => value;
const tombstoneIcon = '<svg viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 16V8a5 5 0 0 1 10 0v8M3 16h14M8 9h4m-2-2v5"/></svg>';
const resurrectIcon = '<svg viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><path d="M10 2v16M3 8h14"/></svg>';
const canExport = item => (item.state === 'active' && item.stage === 'Ready to export') || item.state === 'completed' || (item.state === 'passed' && item.missing_count === 0);
function queueRow(item) {
  const name=item.name||'New candidate', active=item.state==='active';
  const details=`<span class="queue-name">${esc(name)}</span><span class="badge ${stageClass(item.stage)}">${active?esc(queueStageLabel(item.stage)):esc(item.state==='passed'?'Passed':item.state==='completed'?'Completed':'Graveyard')}</span>`;
  return `<button type="button" class="queue-row stage-${stageClass(item.stage)} ${selectedCandidateId===item.id?'selected':''}" data-select-candidate="${item.id}" aria-pressed="${selectedCandidateId===item.id}"><span class="queue-details">${details}</span>${active?`<span class="queue-meta">${item.missing_count} ${item.missing_count===1?'item':'items'} remaining</span>`:''}</button>`;
}
function renderQueueToolbar() {
  const toolbar=root.querySelector('#queue-toolbar');
  if (!toolbar) return;
  const selected=queue.find(item=>item.id===selectedCandidateId && item.state===(listPages[view]||listPages.candidates).state);
  if (!selected) selectedCandidateId=null;
  const newButton=view==='candidates'?'<button type="button" id="new-card" class="queue-icon-button" aria-label="New candidate" title="New candidate"><span aria-hidden="true">+</span></button>':'';
  const deleteButton=selected?`<button type="button" id="delete-selected" class="queue-icon-button ${selected.state==='graveyard'?'danger-button':''}" title="${selected.state==='graveyard'?'Delete forever':'Move to graveyard'}" aria-label="${selected.state==='graveyard'?'Delete forever':'Move to graveyard'} ${esc(selected.name||'New candidate')}">${selected.state==='graveyard'?clearIcon:tombstoneIcon}</button>`:'';
  const resurrectButton=selected?.state==='passed'?`<button type="button" id="resurrect-selected" class="queue-icon-button" title="Resurrect candidate" aria-label="Resurrect ${esc(selected.name||'New candidate')}">${resurrectIcon}</button>`:'';
  const actions=selected?`<div class="queue-toolbar-actions">${selected.state==='active'?'<button type="button" id="open-selected" class="primary">Interview</button>':''}${canExport(selected)?'<button type="button" id="export-selected" class="export-action">Export</button>':''}</div>`:'';
  toolbar.innerHTML=newButton+resurrectButton+deleteButton+actions;
  toolbar.querySelector('#new-card')?.addEventListener('click',async()=>{try{const data=await jsonResponse(await api('/api/scorecards',{method:'POST',body:'{}'}));selectedCandidateId=null;cardFromPayload(data);page='candidate';status('');render();focusEmpty(firstEmpty());}catch(cause){status(cause.message,true)}});
  toolbar.querySelector('#open-selected')?.addEventListener('click',()=>openCard(selected.id));
  toolbar.querySelector('#export-selected')?.addEventListener('click',()=>exportPDF(selected.id));
  toolbar.querySelector('#delete-selected')?.addEventListener('click',()=>confirmDeleteScorecard(selected));
  toolbar.querySelector('#resurrect-selected')?.addEventListener('click',async event=>{
    event.currentTarget.disabled=true;
    try {
      await jsonResponse(await api(`/api/scorecards/${selected.id}/resurrect`,{method:'POST',body:JSON.stringify({revision:selected.revision})}));
      selectedCandidateId=null;queue=await jsonResponse(await api('/api/scorecards'));render();status('Candidate returned to Candidates.');
    } catch(cause) {queue=await jsonResponse(await api('/api/scorecards'));render();status(cause.message,true);}
  });
}
function confirmDeleteScorecard(item) {
  const permanent=item.state==='graveyard', name=item.name||'New candidate';
  showDialog(`<h2>${permanent?'Delete forever':'Move to graveyard'}?</h2><p>${esc(name)}${permanent?' will be permanently removed.':' can be permanently deleted from the graveyard.'}</p><div class="dialog-actions"><button type="button" id="cancel-card-delete">Cancel</button><button type="button" id="confirm-card-delete" class="${permanent?'danger-primary':'primary'}">${permanent?'Delete forever':'Move'}</button></div>`);
  root.querySelector('#cancel-card-delete').onclick=closeDialog;
  root.querySelector('#confirm-card-delete').onclick=async event=>{
    event.currentTarget.disabled=true;
    try {
      const path=`/api/scorecards/${item.id}${permanent?'/permanent-delete':''}`;
      await jsonResponse(await api(path,{method:permanent?'POST':'DELETE',body:JSON.stringify({revision:item.revision})}));
      closeDialog();queue=await jsonResponse(await api('/api/scorecards'));render();status(permanent?'Scorecard deleted.':'Moved to graveyard.');
    } catch(cause) { closeDialog();queue=await jsonResponse(await api('/api/scorecards'));render();status(cause.message,true); }
  };
}
function teamAccountRow(user) {
  return `<div class="user-row"><div class="user-identity"><strong>${esc([user.first_name, user.last_name].filter(Boolean).join(' ') || user.username)}</strong><span>${esc(user.username)} · ${user.role === 'admin' ? 'Administrator' : 'Team member'}</span></div>${user.role === 'admin' ? `<span class="user-managed">Managed at startup</span>` : `<div class="user-actions"><button type="button" data-reset-user="${user.id}">Reset password</button><button type="button" class="danger-button" data-delete-user="${user.id}">Delete account</button></div>`}</div>`;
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
    root.innerHTML = `${chrome()}<main class="welcome"><div class="login-card"><h1>Sign in</h1><form id="login-form" class="auth-form"><label>Username<input name="username" type="text" autocomplete="username" required></label><label>Password<input name="password" type="password" autocomplete="current-password" required></label><button class="primary">Sign in</button></form><p id="message" role="${error ? 'alert' : 'status'}" class="status ${error ? 'error' : 'success'}">${esc(message)}</p></div></main>`;
    root.querySelector('#login-form').onsubmit = async event => { event.preventDefault(); const form = event.currentTarget; status(''); try { await jsonResponse(await api('/api/login',{method:'POST',body:JSON.stringify({username:form.elements.namedItem('username').value,password:form.elements.namedItem('password').value})})); message=''; error=false; await bootstrap(true); } catch (cause) { status(cause.message,true); } };
    return;
  }
  if (!card) {
    if (!account.first_name || !account.last_name) view = 'settings';
    if (view === 'settings') {
      root.innerHTML = appFrame(`<main class="queue settings-page"><div class="page-heading"><h1>Settings</h1></div><section class="panel"><h2>Account information</h2>${!account.first_name || !account.last_name ? '<p>Add your name before completing interviews.</p>' : ''}<form id="profile-form" class="profile-form"><label>First name<input name="first_name" value="${esc(account.first_name)}" maxlength="60" autocomplete="given-name" required></label><label>Last name<input name="last_name" value="${esc(account.last_name)}" maxlength="60" autocomplete="family-name" required></label><button class="primary">Save name</button></form><dl class="account-details"><div><dt>Username</dt><dd>${esc(account.username)}</dd></div><div><dt>Access level</dt><dd>${account.role === 'admin' ? 'Administrator' : 'Team member'}</dd></div></dl></section></main><p id="message" role="status" class="status ${error ? 'error' : 'success'}">${esc(message)}</p>`);
      root.querySelector('#profile-form').onsubmit = async event => { event.preventDefault(); const form=event.currentTarget; try { const data=await jsonResponse(await api('/api/me',{method:'PUT',body:JSON.stringify({first_name:form.elements.namedItem('first_name').value,last_name:form.elements.namedItem('last_name').value})})); Object.assign(account,data); users=users.map(user=>user.username===account.username?{...user,...data}:user); status('Name saved.'); } catch(cause) { status(cause.message,true); } };
    } else if (view === 'team' && account.role === 'admin') {
      root.innerHTML = appFrame(`<main class="queue team-page"><div class="page-heading"><h1>Team accounts</h1></div><section class="panel"><div class="admin-heading"><div><h2>People with access</h2></div><span class="admin-count">${users.length} ${users.length === 1 ? 'account' : 'accounts'}</span></div><div class="user-list">${users.map(teamAccountRow).join('')}</div></section><section class="panel"><h2>Backup and restore</h2><p>Download all scorecards and team accounts. Restore replaces the current data and signs out team members. Your admin login remains set by the server environment.</p><div class="dialog-actions"><button type="button" id="download-backup">Download backup</button><form id="restore-form"><input type="file" name="backup" accept=".json,application/json" required><button type="submit" class="danger-button">Restore backup</button></form></div></section><section class="panel create-user"><h2>Add an account</h2><form id="create-user-form" class="profile-form"><label>First name<input name="first_name" maxlength="60" autocomplete="off" required></label><label>Last name<input name="last_name" maxlength="60" autocomplete="off" required></label><button class="primary">Create account</button></form></section></main><div id="export-dialog"></div><p id="message" role="status" class="status ${error ? 'error' : 'success'}">${esc(message)}</p>`);
      root.querySelector('#create-user-form').onsubmit = async event => { event.preventDefault(); const form=event.currentTarget, button=form.querySelector('button'); button.disabled=true; try { const data=await jsonResponse(await api('/api/users',{method:'POST',body:JSON.stringify({first_name:form.elements.namedItem('first_name').value,last_name:form.elements.namedItem('last_name').value})})); users.push({id:data.id,username:data.username,role:'user',first_name:data.first_name,last_name:data.last_name}); users.sort((a,b)=>a.username.localeCompare(b.username)); render(); showCredentials(data.username,data.password); } catch(cause){status(cause.message,true); button.disabled=false} };
      root.querySelector('#download-backup').onclick=async()=>{try{const response=await api('/api/backup');if(!response.ok)throw Error((await response.json()).error);const url=URL.createObjectURL(await response.blob());const link=document.createElement('a');link.href=url;link.download='scoreable-backup.json';link.click();setTimeout(()=>URL.revokeObjectURL(url),60000)}catch(cause){status(cause.message,true)}};
      root.querySelector('#restore-form').onsubmit=async event=>{event.preventDefault();const file=event.currentTarget.elements.namedItem('backup').files[0];if(!file)return;if(!confirm('Replace all current scorecards and team accounts with this backup?'))return;try{const result=await jsonResponse(await api('/api/backup',{method:'POST',headers:{'Content-Type':'application/json'},body:file}));users=await jsonResponse(await api('/api/users'));queue=await jsonResponse(await api('/api/scorecards'));account=await jsonResponse(await api('/api/me'));render();status(`Restored ${result.scorecards} scorecards and ${result.users} team accounts.`)}catch(cause){status(cause.message,true)}};
      bindTeamControls();
    } else {
      const listPage=listPages[view]||listPages.candidates;
      const filtered=queue.filter(item=>item.state===listPage.state);
      if (!filtered.some(item=>item.id===selectedCandidateId)) selectedCandidateId=null;
      root.innerHTML=appFrame(`<div id="queue-toolbar" class="queue-toolbar" role="toolbar" aria-label="Candidate actions"></div><main class="queue"><div class="queue-heading"><div class="queue-heading-title"><h1>${listPage.title}</h1><span class="queue-count">${filtered.length}</span></div></div><div class="queue-list">${filtered.length?filtered.map(queueRow).join(''):`<div class="empty-queue"><strong>No scorecards here</strong></div>`}</div></main><div id="export-dialog"></div><p id="message" role="status" class="status ${error?'error':'success'}">${esc(message)}</p>`);
      renderQueueToolbar();
      root.querySelectorAll('[data-select-candidate]').forEach(button=>button.onclick=()=>{
        selectedCandidateId=Number(button.dataset.selectCandidate);
        root.querySelectorAll('[data-select-candidate]').forEach(row=>{const selected=Number(row.dataset.selectCandidate)===selectedCandidateId;row.classList.toggle('selected',selected);row.setAttribute('aria-pressed',String(selected));});
        renderQueueToolbar();
      });
    }
    bindShell(); return;
  }
  root.innerHTML = appFrame(`<main class="workspace"><div class="scorecard-controls"><nav class="page-nav" aria-label="Scorecard sections"><div class="section-links">${pages.map(([key, label], i) => `<button type="button" data-page="${key}" class="${key === page ? 'active' : ''}" ${key === page ? 'aria-current="step"' : ''}><span class="section-label">${label}</span><small class="section-count"></small></button>`).join('')}</div></nav><div class="scorecard-toolbar"><div id="availability-toolbar" class="availability-toolbar" hidden></div>${page==='face_to_face'||page==='final'?`<div class="toolbar-grade"><span>Grade</span><strong id="grade-letter">${grade(card.interviews[page].answers).letter || '—'}</strong><small id="grade-detail" class="sr-only">${grade(card.interviews[page].answers).count ? `${grade(card.interviews[page].answers).average} / 4 · ${grade(card.interviews[page].answers).count} of 5 scored` : 'Score competencies below'}</small></div>`:''}<button type="button" id="jump-empty" aria-label="Go to first empty" title="Go to first empty"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="15" cy="4" r="2"/><path d="m12 8-3 4 3 2 2 4m-2-10 4 3 3-1m-7 4-3 3-4 1m9 0 3 3"/></svg></button></div></div><div class="page-content">${page === 'candidate' ? candidatePage() : page === 'availability' ? availabilityPage() : interviewPage(page)}<div class="page-bottom"><button type="button" id="next">${page === 'final' ? (readyToExport() ? 'Return to queue to export' : 'Review missing items') : `Continue to ${pages[pages.findIndex(([key]) => key === page) + 1][1]}`}</button></div></div></main><div id="export-dialog"></div><p id="message" role="status" class="status ${error ? 'error' : 'success'}">${esc(message)}</p>`);
  syncSectionProgress();
  root.querySelectorAll('[data-page]').forEach(button => button.onclick = () => setPage(button.dataset.page));
  root.querySelector('#jump-empty').onclick=jumpToEmpty;
  root.querySelector('#next').onclick = () => page === 'final' ? (readyToExport() ? backQueue() : reviewMissing()) : setPage(pages[pages.findIndex(([key]) => key === page) + 1][0]);
  root.querySelectorAll('[data-path]').forEach(element => element.addEventListener('input', event => {
    if (element.dataset.path.endsWith('.recommendation') && element.value === 'Do not Hire' && event.detail !== 'confirmed') {
      const previous = valueAt(card, element.dataset.path) || '';
      element.value = previous;
      showDialog(`<h2>Move candidate to Passed?</h2><p>Choosing Do not Hire will move ${esc(card.candidate_name || 'this candidate')} to the Passed section.</p><div class="dialog-actions"><button type="button" id="cancel-pass">Cancel</button><button type="button" id="confirm-pass" class="danger-primary">Move to Passed</button></div>`);
      root.querySelector('#cancel-pass').onclick=closeDialog;
      root.querySelector('#confirm-pass').onclick=()=>{closeDialog();element.value='Do not Hire';element.dispatchEvent(new CustomEvent('input', {bubbles:true, detail:'confirmed'}));};
      return;
    }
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
    updateInterviewAttribution();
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
  root.querySelectorAll('.competency-notes textarea').forEach(element => { sizeCompetencyNote(element); element.addEventListener('input', () => sizeCompetencyNote(element)); });
  bindShell();
}
function bindLogout() { root.querySelector('#logout').onclick = async () => { try { if (card) await saveCard(); await api('/api/logout',{method:'POST',body:'{}'}); account=null; csrf=''; card=null; queue=[]; view='candidates'; status(''); window.location.hash=''; render(); } catch(cause){status(cause.message,true)} }; }
async function openCard(id) { try { const data=await jsonResponse(await api(`/api/scorecards/${id}`)); if(data.state!=='active'){queue=await jsonResponse(await api('/api/scorecards'));render();status('Candidate is no longer in Candidates.');return;} cardFromPayload(data); page=resumePage(); status(''); render(); window.scrollTo(0,0); focusEmpty(firstEmpty()); } catch(cause){status(cause.message,true)} }
async function backQueue() { try { await saveCard(); card=null; cardId=null; queue=await jsonResponse(await api('/api/scorecards')); status(''); render(); window.scrollTo(0,0); } catch(cause){status(cause.message,true)} }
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
    const latest=await jsonResponse(await api(`/api/scorecards/${id}`));
    if (latest.missing?.length) { showMissing(latest.missing); return; }
    const response=await api(`/api/scorecards/${id}/export`,{method:'POST',body:'{}'});
    if (!response.ok) {const data=await response.json();throw Error(data.error||'Export failed.');}
    exportToken=response.headers.get('X-Export-Token');
    const blob=await response.blob(), url=URL.createObjectURL(blob), link=document.createElement('a');
    link.href=url;link.download=(response.headers.get('Content-Disposition')?.match(/filename="([^"]+)"/)||[])[1]||'scorecard.pdf';document.body.append(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(url),60000);
    if (!exportToken) { status('PDF downloaded.');return; }
    showDialog(`<h2>Confirm PDF download</h2><p>Check that ${esc(link.download)} opens. This candidate will move to Completed.</p><div class="dialog-actions"><button type="button" id="keep-card">Keep in queue</button><button type="button" id="confirm-export" class="primary">Move to Completed</button></div>`);
    root.querySelector('#keep-card').onclick=closeDialog;
    root.querySelector('#confirm-export').onclick=async()=>{try{await jsonResponse(await api(`/api/scorecards/${id}/confirm-export`,{method:'POST',body:JSON.stringify({token:exportToken})}));exportToken='';closeDialog();queue=await jsonResponse(await api('/api/scorecards'));render();status('Moved to Completed.');}catch(cause){status(cause.message,true)}};
  } catch(cause) {status(cause.message,true)}
}
function showDialog(html) {root.querySelector('#export-dialog').innerHTML=`<div class="dialog-backdrop"><section class="dialog panel" role="dialog" aria-modal="true">${html}</section></div>`;}
function closeDialog(){root.querySelector('#export-dialog').innerHTML='';}
async function bootstrap(afterLogin=false){try{account=await jsonResponse(await api('/api/me'));csrf=account.csrf;queue=await jsonResponse(await api('/api/scorecards'));if(account.role==='admin')users=await jsonResponse(await api('/api/users'));if(account.role!=='admin' && view==='team')view='candidates';render();}catch(cause){account=null;csrf='';render();if(afterLogin)status(cause.message||'Could not finish signing in.',true);}}
window.addEventListener('hashchange', async () => {
  if (!account) return;
  let next=viewFromHash();
  if (next==='team' && account.role!=='admin') next='candidates';
  if (next===view && !card) return;
  try {
    if (card) await saveCard();
    card=null;cardId=null;view=next;status('');
    if (view==='team') users=await jsonResponse(await api('/api/users'));
    else if (view!=='settings') queue=await jsonResponse(await api('/api/scorecards'));
    render();
  } catch(cause) {status(cause.message,true);}
});
setInterval(async()=>{if(!account)return;try{if(card){if(dirty.size||saving||root.querySelector('#export-dialog')?.innerHTML)return;const latest=await jsonResponse(await api(`/api/scorecards/${cardId}`));if(latest.state==='passed'){card=null;cardId=null;queue=await jsonResponse(await api('/api/scorecards'));render();status('Candidate moved to Passed.');return;}if(latest.revision!==revision){cardFromPayload(latest);render();status('Updated with a teammate’s changes.');}}else{if(root.querySelector('#export-dialog')?.innerHTML)return;const next=await jsonResponse(await api('/api/scorecards'));if(JSON.stringify(next)!==JSON.stringify(queue)){queue=next;if(view!=='team'&&view!=='settings')render();}}}catch{}},15000);
bootstrap();
