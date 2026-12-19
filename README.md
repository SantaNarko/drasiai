# Drąsiai

**Drąsiai** is an online **Truth or Dare** game for friends. One person creates a room and the others join with a 4-letter code, on a phone or a computer. A bottle spins and picks who has to answer. That player chooses **Truth** or **Dare**, everyone sees the task, and the scores add up.

The game is in **Lithuanian and English**. The room's host picks the age level of the cards: **14+**, **16+** or **18+**.

The host also picks one of three game modes:

- **Truth or dare:** the bottle picks a player, who chooses truth or dare.
- **Spin the bottle:** the player who spun and the player the bottle points at do a task together, like dancing, a secret handshake or acting out a movie scene.
- **Both:** mixes the two.

Turn on **players make up the questions** to let the player who spun write the question or task. The cards are still there for when nobody has an idea.

<p align="center"><img src="assets/screenshot.jpg" width="720" alt="The room code with the player list, the bottle pointing at a player who chooses Truth or Dare, and a dare card"></p>

## How to play

1. Open the game: in a browser using the game link, or in the app (see Download).
2. Type your name, pick an avatar and press **Create a room**. Choose the age level and the card language.
3. Friends type the code and press **Join**. You can also press **Invite** to send them a link.
4. The host presses **Start the game** and spins the bottle 🍾.
5. The bottle picks a player, who chooses **Truth** (answer honestly) or **Dare** (do the task).
6. When the task is done, that player presses **Done** or **Chicken**. Then they spin the bottle for the next turn.

**Points:** truth +1, dare +2, a bottle task +1 for both players, chicken −1. The 🏆 **Scores** button shows the table.

**Your own tasks:** press ✍︎ and write your own questions or dares. They come up for the other players now and then, never for you.

### Age levels

| Level | What the cards are like |
|---|---|
| **14+** | Fun questions and silly dares for everyone |
| **16+** | Bolder: crushes, messages, secrets |
| **18+** | The most personal: dates, exes, embarrassing stories. In spin the bottle, a slow dance or a kiss on the cheek. There is no sexual content at any level. |

Each level also uses the cards of the lower levels. The host has to confirm that everyone is 18 before choosing 18+.

## Download

Get the newest version from **[Releases](https://github.com/Vakajank-cy/drasiai/releases/latest)**.

**Players** need just one of these:

| Device | File |
|---|---|
| Any phone or computer | open the game link in a browser, nothing to install |
| Windows 10 / 11 | `Drasiai-Setup-<version>.exe` or `Drasiai-<version>-portable.exe` |
| Mac | `Drasiai-<version>-mac-arm64.dmg` (Apple chip) or `-mac-x64.dmg` (Intel) |
| Android | `Drasiai.apk` (allow "Install unknown apps") |
| iPhone | `Drasiai.ipa` (sideload with AltStore or Sideloadly) |

**Only the host of the game** needs the server: `DrasiaiServer-windows.exe`, `DrasiaiServer-linux` or `DrasiaiServer-mac-arm64` / `-mac-x64`.

## Run your own server

The server is one small program. It serves the game page and runs the rooms, keeping everything in memory (nothing is saved).

```
DrasiaiServer-windows.exe -port 8700
```

Then open `http://localhost:8700` in a browser. People on the same Wi-Fi can open `http://<your computer's IP>:8700`.

- **Play over the internet:** put the server behind HTTPS. For example, with [Tailscale Funnel](https://tailscale.com/kb/1223/funnel): `tailscale funnel --bg --https=8443 http://localhost:8700`.
- **Point the apps at your server:** in the apps, open ⚙︎ **Settings → Server address** and enter your server's address.
- **Start with Windows:** on Windows, `-autostart` makes the server start when you sign in, and `-no-autostart` turns that off.

**Limits:** up to 16 players per room. A room disappears after 3 hours without play. Actions per address are rate-limited.

## Build

```
cd server
cp ../index.html web/index.html
go test ./...
go build -o drasiai-server .
```

The game page is a single file, `index.html`, with no libraries. The server is Go, using only the standard library. The **Build release files** workflow makes the apps and the servers.


## Windows installer

The Windows installer is made with [Nova Setup](https://github.com/Vakajank-cy/nova-setup). It needs no administrator rights, replaces an older Drąsiai installation, and adds Drąsiai to **Settings → Apps** with an uninstaller. If Windows SmartScreen warns you, choose **More info → Run anyway**. See the [code signing policy](CODE_SIGNING.md).

## License

[MIT](LICENSE) © 2026 Vakaris Jonas Jankauskas
