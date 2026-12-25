# Kitchen Hub

A kitchen dashboard for an iPad: recipes, step-by-step cooking with timers, calendar and tasks,
with Gemini as sous-chef and Telegram as remote control.
One Go binary with a SQLite file; the screen is an Expo web app.

## Start

You need Go 1.26+, Node 24+ and Google Chrome (for the UI tests).

```bash
cp .env.example .env    # then fill in the keys you have; all of them are optional
make setup
make run                # http://127.0.0.1:8080
```

`make help` lists everything else. API documentation is at `/api/docs`.

## Telegram

1. Create a bot with [@BotFather](https://t.me/BotFather) and put the token into `TELEGRAM_BOT_TOKEN`.
2. Start the app and write anything to the bot. The log shows `ignored a telegram message` with your `user_id`.
3. Put both of your ids into `ALLOWED_TELEGRAM_USER_IDS`, separated by a comma, and restart.
4. Each of you sends `/start` once. Telegram does not let bots write first, so timer alerts need this.

## On the iPad

Install [Tailscale](https://tailscale.com) on the laptop and the iPad, then run `make serve-https`.
Open the `https://….ts.net` address in Safari and choose Share → Add to Home Screen.
Copy Prompt needs this HTTPS address.

The app has no login: everyone in your tailnet can use it. Do not expose it to the internet.

## Backups

`make backup` writes a snapshot to `data/backups`. For daily copies to Google Drive, install and configure
[rclone](https://rclone.org/drive/), set `RCLONE_REMOTE`, and schedule `scripts/backup.sh` (example inside).

## Development

See [development-approach.md](development-approach.md).
