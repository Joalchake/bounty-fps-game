# Bounty Yard

Bounty Yard is a LAN arena shooter for 2–16 players. The Windows host runs the match and plays in a browser. The player branch serves the same client through GitHub Pages.

## Play

1. Run **BountyYardHost.exe** on the host's Windows PC. Keep its console open.
2. Enter your name in the browser the host opens, then choose **Open lobby**.
3. Copy the eight-character code for your Wi-Fi or Ethernet adapter. Friends on the same LAN enter it on your GitHub Pages site in a current Chrome or Edge browser. Allow local network access if prompted.
4. With at least two players connected, choose the rules and start the round. Each player picks a weapon and deploys.

If GitHub Pages is unavailable, guests can try the LAN address printed beside the join code in the host console. That address serves the same client directly. The browser and the host must be able to reach each other on the network. The host listens on TCP port 27182.

## Match rules

- Free-for-all uses each player's current bounty. Everyone begins at 1. An elimination transfers the defeated player's current bounty to the winner and resets the defeated player's bounty to 1.
- Teams are Amber and Teal. The host can assign players in the lobby or shuffle balanced teams each round. Friendly fire is off. A team's score is the sum of each teammate's bounty above 1.
- A 3–15 minute match ends when the clock runs out. The highest current bounty or team score wins, and matching scores draw. A target match ends when anyone reaches the host's 5–30 target.
- Each spawn gives five seconds of invincibility and prevents shooting for the first three seconds. After an elimination, wait two seconds, choose a weapon, and deploy.
- Switchyard opens more of its warehouses, lanes, and freight yard for larger groups. Players who join during a round can deploy in the next one.

Use **W A S D** to move, the mouse to aim, the left button to shoot, **R** to reload, and **Tab** to see the scoreboard. Press **Esc** to release the mouse.

## Build and publish

From the source directory with Go 1.24 or later installed:

```powershell
go test ./...
go build -trimpath -ldflags="-s -w" -o BountyYardHost.exe .
```

Use the branches as follows.

| Branch | Files |
| --- | --- |
| `main` | Everything in the source archive, including the `web` directory |
| `host` | `BountyYardHost.exe` and this README |
| `player` | The contents of the player archive at the branch root, with `index.html` beside `arena.json` |

In GitHub, select **Settings → Pages → Deploy from a branch**, pick **player** and **/ (root)**, then save. Share the Pages URL with the players. The normal `github.io` origin works without host-side configuration. For a custom HTTPS domain, launch the host with `-origin https://your-domain.example`.

For local development, use `go run .` from the source directory. Use `-no-open` to print the host URL without launching a browser.
