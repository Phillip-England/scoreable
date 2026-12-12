# Scoreable

A shared interview scorecard queue. Active scorecards live in SQLite until a completed card is exported as a PDF and a user confirms that the download was received, or someone deletes a card from the queue. Everyone with an account can edit the same cards.

## Run locally

Requires Go 1.27 or newer. Set `ADMIN_USERNAME` and a strong, unique `ADMIN_PASSWORD` in the ignored `.env` file, then run:

```sh
make run
```

Open `http://localhost:8080/` and sign in with the credentials in `.env`. Never commit or share that file. Local startup listens on `127.0.0.1` so the app is not exposed to other devices on your network. The local database is `data/scoreable-current.sqlite`; set `SCOREABLE_DB_PATH` to use another path. On **Team accounts**, the admin can create teammate accounts, reset their passwords, and delete their accounts. Account creation supplies an unused two-word username and a random 64-character password. Password resets generate a new 64-character password and end the teammate's sessions immediately; deleting an account also ends sessions while keeping shared scorecards. Copy generated passwords when shown because they cannot be viewed again. Passwords are hashed. The admin password is synchronized from the environment at startup, so changing it there rotates the bootstrap admin password.

## Workflow

1. Sign in and create a new scorecard.
2. Fill in candidate details, weekly availability from Monday through Saturday, and both interviews. Select a day tile to mark it unavailable or enter start and end times in 30-minute increments, with a separate AM/PM choice. In a completed day's editor, choose **Copy** to apply its availability to other days. Each interview needs its date, interviewer, recommendation, notes, and a score and comment for every competency. The queue shows New, Awaiting face to face, Awaiting final interview, or Ready to export. A card may be opened and edited by any account. Changes save automatically; conflicting edits to the same field are surfaced for review.
3. Once the queue shows **Completed**, select **Export PDF** on that candidate. The server checks completeness and downloads a one-page PDF with the candidate's details, compact availability, interview decisions, and expanded note excerpts. Its final grade averages all ten competency grades across both interviews. Only the visible report content is included in the PDF; full unabridged notes are not embedded. The card remains in the queue at this point.
4. Open the downloaded PDF and confirm receipt in the dialog. Only then does Scoreable delete the scorecard. Leaving the dialog or choosing **Keep scorecard** retains it. If anyone edits the card after the PDF was prepared, confirmation is rejected and a fresh export is required.

To discard a scorecard without exporting it, open **Delete mode** on the queue and select **Delete** beside the candidate. Confirm the deletion in the dialog. If a teammate edits that scorecard after the queue loads, refresh before deleting it.

Export confirmation deletes application data; it cannot revoke downloaded copies or copies in external backups. Store exported PDFs according to your organization's retention policy. The application uses SQLite secure deletion and checkpoints its write ahead log after confirmed deletion.

The previous login free version kept data only in a PDF and browser tab. Its old `data/scoreable.sqlite` database is not read or changed by this version. The new database has a separate filename.

One-page PDF examples from local review are in the ignored `data/previews/` directory. Queue contents vary; local records and previews are not part of a fresh deployment.

## Deployment with Uppr

`schema.json` declares `APP_PORT`, `ADMIN_USERNAME`, and `ADMIN_PASSWORD`. Put the real credential values in Uppr's `config/.env` using `uppr prepare <app>`; do not commit them. Set the deployment domain in `schema.json` before installation. Uppr also needs a Git remote for this app. The container sets `APP_HOST=0.0.0.0`, listens on `$APP_PORT` (default `8080`), and stores SQLite data in `/app/data`. Uppr must persist that directory. `config/` and `data/` are excluded from Git and the Docker build context.

```sh
make check
```
