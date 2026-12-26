# Running Kitchen Hub

## On a Mac (now)

```bash
make laptop-start    # installs a background service; run it again after an update or a change of .env
make serve-https     # once: publishes it to your tailnet
make laptop-stop     # stops and removes the service and the nightly backup, keeps the data
```

launchd starts the app when you log in and restarts it after a crash. The log is in `data/service.log`.
The Mac stays awake while it is plugged in and **the lid is open**. With a closed lid it sleeps, and the iPad shows *Offline*.

The service uses `ADDR` from `.env` (port 8080 by default) and `./data`. For development next to it, run
`ADDR=127.0.0.1:8081 DATA_DIR=./data-dev ./bin/cooky`.

Every night at 03:30 a second job makes a [backup](../README.md#backups); its log is `data/backup.log`. A Mac that sleeps at that time
makes it after waking up, and tries for five minutes until the network is back. If a backup fails, the Mac shows a notification. To try it now, run `make backup`, or the job itself:
`launchctl kickstart gui/$(id -u)/com.justcreature.cooky.backup`.

Reels need `yt-dlp`. With Apple silicon: `brew install yt-dlp`. Homebrew has nothing ready-made for Intel Macs and would build for
hours; there, use the official file:
`sudo mkdir -p /usr/local/bin && sudo curl -L https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_macos -o /usr/local/bin/yt-dlp && sudo chmod +x /usr/local/bin/yt-dlp`.
Instagram changes often, so upgrade it when downloads start to fail (`brew upgrade yt-dlp` or `sudo yt-dlp -U`).

## On a Raspberry Pi (later)

You need a Pi 4 or 5 with the 64-bit Raspberry Pi OS and SSH access.

1. **Install:** `make deploy-pi PI=pi@raspberrypi.local`. Run the same command for every update.
2. **Settings:** on the Pi, `sudo nano /etc/cooky/env`. Copy the values from your `.env`. `DATA_DIR` has no effect there:
   the data is always in `/var/lib/cooky`. Write values without quotes or spaces.
3. **Move the data.** Stop both sides first, so that no change is lost:

   ```bash
   make laptop-stop                                                   # on the Mac
   ssh pi@raspberrypi.local sudo systemctl stop cooky
   rsync -a --rsync-path="sudo rsync" data/ pi@raspberrypi.local:/var/lib/cooky/
   ssh pi@raspberrypi.local "sudo chown -R cooky:cooky /var/lib/cooky && sudo systemctl start cooky"
   ```

4. **HTTPS:** install [Tailscale](https://tailscale.com/download/linux) on the Pi and run `sudo tailscale serve --bg http://127.0.0.1:8080`.
   The address changes, so update `PUBLIC_URL`, the redirect URI in the Spotify dashboard, and the icon on the iPad.
5. **Reels:** `sudo curl -L https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux_aarch64 -o /usr/local/bin/yt-dlp && sudo chmod +x /usr/local/bin/yt-dlp`
6. **Backups:** `sudo apt install rclone`, then `sudo -u cooky rclone config --config /var/lib/cooky/rclone.conf`, and set `RCLONE_REMOTE`
   in `/etc/cooky/env`. A timer copies the backups every night at 03:30. Test it with `sudo systemctl start cooky-backup`.

Look at the log with `journalctl -u cooky -f`.

## The iPad as a kitchen screen

1. Install Tailscale on the iPad and sign in.
2. Open the `https://….ts.net` address in Safari, then Share → **Add to Home Screen**, and open the app from there.
3. Settings → Display & Brightness → Auto-Lock → **Never**.
4. Lock it to the kitchen. Choose one:
   - **Guided Access** (Settings → Accessibility) keeps the iPad in this one app. Start it with a triple click. This is the strictest way.
   - **Screen Time → Downtime**, every day, all day, with a passcode. Allow only what the kitchen needs:
     Safari, Tailscale, Spotify and YouTube.
5. Battery: a tablet that is always at 100 % ages quickly. Put the charger on a smart plug that switches on for
   a few hours twice a day, so that the battery stays between about 20 and 80 %.
