# Charging Dock (WoW Mobile Companion App)

![Charging Dock: the window of the program](docs/charging-dock.jpg)

The official companion app for the [WoW Mobile](https://github.com/boyaloxer/wow-mobile) addon. Some extensions may require this due to game limitations.

## Download

**[Get it for Windows or Mac](https://github.com/boyaloxer/wow-mobile-charging-dock/releases/latest)**: pick the zip for your computer under **Assets**.

1. Unzip it anywhere and open the program.
2. Follow what it says for the apps you have.
3. Leave it open while you play. The game sees new data after `/reload`, and new pictures after a restart.

Windows and macOS warn the first time, because the program isn't signed by a known publisher. On Windows press **More info**, then **Run anyway**. On a Mac
(macOS 13 or newer) allow it under System Settings > Privacy & Security. Tried on a Mac with Market; Logs, Blue Posts, Sims and Custom Art not yet.

## What each app gets

| App | What it brings |
|---|---|
| **[Market](https://github.com/boyaloxer/wow-mobile-market)** | Your auction house's prices, once an hour. Data by [Umbral Market](https://umbralmarket.com/forever) |
| **[Logs](https://github.com/boyaloxer/wow-mobile-logs#your-warcraft-logs-key)** | Rankings, players, guilds and fights, with your own free key. Data by [Warcraft Logs](https://www.warcraftlogs.com) |
| **[Blue Posts](https://github.com/boyaloxer/wow-mobile-blue-posts)** | What Blizzard writes about WoW Forever, from [its forum](https://us.forums.blizzard.com/en/wow), looked at every minute. The feed of [WoW Forever Info](https://wowforeverinfo.com/blue-tracker/) helps to find replies. No key |
| **[Sims](https://github.com/boyaloxer/wow-mobile-sims)** | The simulator of [WoWSims](https://github.com/wowsims/forever), from their own releases: checked against their checksums, tried out before it is used, looked for anew every 6 hours. Every class and spec it simulates, set up by the code of its own page. It runs on your computer and sends nothing anywhere |
| **[Custom Art](https://github.com/boyaloxer/wow-mobile-custom-art#adding-your-own)** | Your own pictures and fonts, turned into what the game can show, with glass in the colors of each picture. Nothing goes online |

## Is it safe?

- **You can check it.** All of its code is here, and `checksums.txt` beside the downloads lets you check that yours arrived intact.
- **It doesn't touch the game.** It never reads the game's memory, presses keys or changes the game's own files.
- **Your key is yours.** It stays on your computer, goes to Warcraft Logs only, and is never shown again. On Windows it has the protection Windows uses for
  its own passwords.
- **Only you can open its page.** `http://127.0.0.1:47616` can't be reached from another computer.
- **It writes only its own folders** in AddOns, all starting with `WoWMobile_`, and reads what your phone saved: starred items, what Logs asked for and
  where you play.

## Good to know

- **Something isn't working?** Each app has a `#log` page that says what happened, with a button to copy it. Your key is never in it.
- Its settings are in `%AppData%\WoWMobileChargingDock`, on a Mac in `~/Library/Application Support/WoWMobileChargingDock`.

## For developers

Just want to use it? You don't need any of this: the [download](#download) is ready to run.

<details>
<summary><b>Build it from the code</b></summary>

1. Install [Go](https://go.dev/dl/) (1.26 or newer).
2. On this page press **Code**, then **Download ZIP**, and unzip it.
3. Open a terminal in that folder and run `go build`. It makes `dock.exe` on Windows, or `dock` on a Mac.

`go test ./...` runs the tests.

</details>

<details>
<summary><b>Releases and rules, for maintainers</b></summary>

**A release.** `python3 package.py` puts both downloads in `dist`. It needs Go, Pillow, and [rcodesign](https://github.com/indygreg/apple-platform-rs/releases)
for the Mac app; with MinGW's `windres` it also renews the icon and version of the Windows program. Then make a release here with the
tag `v` and the version, such as `v0.20`, and upload all three files: both downloads and `checksums.txt`. Without `checksums.txt` nobody is offered the
update. Neither program is signed by a known publisher, so Windows and macOS warn the first time.

**Umbral Market's terms.** One request per auction house an hour, whole houses and not single items, a User-Agent that names the tool, a credit wherever
prices show, and the data isn't sold or published again: never ship a `Data.lua`.

**Warcraft Logs.** Nothing before the player pressed Allow. With half of the hour's points used it gets nothing ahead of time, and it stops before they run out. Scores have an hourly limit of their own, a smaller one: whoever asks comes first, a guild's scores next, and nobody is asked for again who hasn't raided since.

**Blizzard's forum.** One question at a time with a second between them, only while somebody has the app, and never what its `robots.txt` keeps programs away from
(tracker pages under `/g`, search, the feeds of topics). From WoW Forever Info only the feed, once an hour: its links and short summaries, with a credit.

</details>

## License

Copyright (C) 2026 boyaloxer. Free software under the [GPL-2.0-only](LICENSE).

Forks are welcome. The license asks you to keep the copyright notices, say what you changed, and share your version's source under the same license.
Please also link back here and give your version a name and an icon of its own, so nobody mistakes it for this one.

Not affiliated with Umbral Market, Warcraft Logs or Blizzard Entertainment.
