# Scoreable

A shared interview scorecard queue. Scorecards stay in SQLite through export and can be re-exported later. Everyone with an account can edit active cards.

## Run locally

Requires Go 1.27 or newer. Set `ADMIN_USERNAME` and a strong, unique `ADMIN_PASSWORD` in the ignored `.env` file, then run:

```sh
make run
```

Open `http://localhost:8080/` and sign in with the credentials in `.env`. Never commit or share that file. Local startup listens on `127.0.0.1` so the app is not exposed to other devices on your network. The local database is `data/scoreable-current.sqlite`; set `SCOREABLE_DB_PATH` to use another path. On **Team accounts**, the admin enters each teammate's first and last name when creating an account. Account creation supplies an unused two-word username and a random 64-character password; names are not used to sign in. Existing users, including the bootstrap admin, can set their names in **Settings**. Password resets generate a new 64-character password and end the teammate's sessions immediately; deleting an account also ends sessions while keeping shared scorecards. Copy generated passwords when shown because they cannot be viewed again. Passwords are hashed. The admin username and password are read from the environment and are never stored in SQLite. Changing them takes effect on restart and ends admin sessions. In **Team accounts**, use **Download backup** to save scorecards and team accounts as JSON. On a fresh installation, set `ADMIN_USERNAME` and `ADMIN_PASSWORD`, sign in, then use **Restore backup** to replace the current data. Team sessions are ended. Keep the backup private: it contains team password hashes and scorecard data.

## Workflow

1. Sign in and create a scorecard. The editor opens at the first empty field. Use **Go to first empty** to return to unfinished work.
2. Enter candidate details, availability, and both interviews. The availability table shows Monday through Saturday at once, with every day set to Off on a new scorecard. At least one available day with valid hours is required. Select a day to copy it or clear it back to Off. Choose **Off** for an unavailable day, or select start and end times from 5:00 AM onward; End offers only times after Start. **Copy** a complete day and **Paste** it into other days. Changes save automatically; conflicting edits are shown for review.
3. The face to face recommendation is **Move to Final Interview** or **Do not Hire**. The final recommendation is **Hire** or **Do not Hire**. Either **Do not Hire** choice moves the candidate to Passed when the change saves, even if the scorecard is incomplete. New competency grades use A, B, or C. When an interview is complete, the app records the signed-in person's profile name and the completion date in their browser's time zone. Recommendations, competency scores, and notes are required for export.
4. A fully completed candidate marked **Hire** stays in Candidates as **Ready to export**. Export the PDF and confirm the download to move them to Completed. Completed and fully filled out Passed scorecards can regenerate the PDF from saved data. PDFs are never stored on the server.
5. **Move to graveyard** is available on Candidates, Completed, and Passed, including incomplete scorecards. Only Graveyard offers **Delete forever**, which permanently removes that scorecard's application data.

The previous login free version kept data only in a PDF and browser tab. Its old `data/scoreable.sqlite` database is not read or changed by this version. The current database uses `data/scoreable-current.sqlite`.

## Deployment with Uppr

`schema.json` declares `APP_PORT`, `ADMIN_USERNAME`, and `ADMIN_PASSWORD`. Put the real credential values in Uppr's `config/.env` using `uppr prepare <app>`; do not commit them. Set the deployment domain in `schema.json` before installation. Uppr also needs a Git remote for this app. The container sets `APP_HOST=0.0.0.0`, listens on `$APP_PORT` (default `8080`), and stores SQLite data in `/app/data`. Uppr must persist that directory. `config/` and `data/` are excluded from Git and the Docker build context.

```sh
make check
```
