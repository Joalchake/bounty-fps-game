# Bounty Yard

Bounty Yard is a browser shooter for up to 16 players. The Go server runs each match and serves the game website. Players can join from different networks.

## Play

1. Open the game's Render HTTPS address.
2. Enter your name and select **Host lobby**.
3. Share the randomly generated eight-character code or invite link. Friends open the same website, enter their names, and select **Join lobby**.
4. Choose a mode and start when everyone is ready. If the lobby creator leaves, the server keeps the lobby open for the remaining players and passes lobby controls to the longest-connected player.

The server stores code lookups in memory. An AES-256-GCM encrypted entry holds the game server's internal IP address and a random room ID. The invite shows the public website address and code. The game server removes the code when everyone leaves or their seats expire.

## Deploy on Render Free

Push the source to GitHub's `main` branch, then in Render choose **New → Web Service** and connect the repository. Use these settings.

| Render setting | Value |
| --- | --- |
| Branch | `main` |
| Runtime | Docker |
| Instance type | Free |
| Root directory | Leave blank |
| Dockerfile path | `./Dockerfile` |
| Health check path | `/_yard/health` |

Use the Dockerfile's default command. It listens on the `PORT` Render provides. For manual setups, the server generates its encryption key at startup unless you set `YARD_JOIN_CODE_KEY` to a base64-encoded 32-byte secret. You can also create the service through **New → Blueprint** using the included `render.yaml`, which tells Render to generate the secret.

Once the deploy is live, open the assigned `onrender.com` URL and share it with players. Render Free sleeps after 15 minutes without inbound traffic and can take about a minute to wake. Restarts, redeploys, and sleep clear active lobbies and stashes stored on the instance. [Render Free limits](https://render.com/docs/free)

## Match rules

- Free-for-all uses each player's current bounty. Everyone begins at 1. An elimination transfers the defeated player's current bounty to the winner and resets the defeated player's bounty to 1.
- Teams are Amber and Teal. The host can assign players in the lobby or shuffle balanced teams each round. Friendly fire is off. A team's score is the sum of each teammate's bounty above 1.
- In the bounty modes, a 3–15 minute match goes to the highest current bounty or team score. If the leaders are tied when time runs out, the next elimination wins sudden death for the player who gets it or their team. A target match ends when a player or team reaches the host's 5–30 target.
- Duel is available when exactly two players are in the lobby. The first player to five eliminations wins. Duel scores by kills and has no time limit.
- Each spawn gives five seconds of invincibility and prevents shooting for the first three seconds. In the arena modes, the camera follows your killer after an elimination while you choose your next weapon. You can redeploy after two seconds.
- Players deploy with 150 health. In the arena modes, health regenerates after 2.5 seconds without firing or taking damage.
- Pulse shots spread farther apart during sustained fire. Its crosshair widens with the spread and settles between bursts.
- Switchyard spans 264 × 224 game units at full size, with outer freight lanes and warehouses. Drydock (248 × 202) has a central hull and service berths. Quarry (234 × 208) has rock terraces and crusher lanes. Each arena opens more space for larger lobbies.
- Most Wanted marks the highest personal bounty above 1, including tied leaders. Round highlights show the biggest bounty steal, longest elimination streak in one life, and largest personal bounty deficit closed by taking or tying the lead with an elimination.
- Players who join during a round can watch live and deploy in the next one. While spectating, use the arrow buttons or the Left and Right Arrow keys to switch between living players.
- In the arena modes, nametags are visible through cover. Team matches use Amber and Teal, and free-for-all and Duel use a neutral color.

## Extraction

Raid Frontier Crossing solo or with up to 16 players. The 340 × 284 map has chests, cover between landmarks, and three exits. Choose up to three guns and five medkits from your stash before deploying. Everyone owns a reusable knife, so you can begin a raid with an empty stash. Buy or sell gear for coins in the lobby market.

Press **E** near a chest or body to take its gear and coins. Found guns are usable immediately. Press **H** to consume a medkit and restore up to 45 health. Enter an exit circle and press **E** to deposit your remaining gear and all carried coins in your stash.

Each raid gives you one deployment. Gear and coins you are carrying drop on death or disconnect. Anything you are still carrying when the timer expires is lost. Your stash is personal to the browser profile.

## Controls

Press **1** for Pulse, **2** for Scatter, **3** for Rail, and **Q** for the Knife. You can switch during a fight with those keys. Press **Esc** to release the mouse and click a weapon in the menu, then select **Return to match**. Guns keep their own ammo and finish reloading while holstered.

Use **W A S D** to move, **Space** to jump, the mouse to aim, and the left button to shoot. With the Knife equipped, left-click to slash for 60 damage within 2.2 units. Right-click to throw for 30 damage. The thrown knife flies up to 24 units and stops on impact. You can throw again after one second. Hold the right mouse button to scope with Pulse (1.5× zoom, 50% mouse sensitivity) or Rail (2.5× zoom, 30% mouse sensitivity). Hold **C** or **Left Shift** to crouch at 75% speed. Press **Ctrl** or **X** to toggle forward sprinting at 130% speed. Press **R** to reload, **Tab** to see the scoreboard, or **Esc** to release the mouse.

Tap **C** or **Left Shift** while sprinting to slide in your movement direction. Tap it while descending from a sprint jump to queue a slide with a small speed boost on landing. A slide lasts just over half a second and continues if you release crouch.

| Weapon | Body damage | Headshot damage |
| --- | ---: | ---: |
| Scatter | 45 | 100 |
| Rail | 85 | 150 |
| Pulse | 20 | 30 |

Scatter values are for a full eight-pellet blast. Partial hits deal a share of that damage for each pellet that lands.

## Run a LAN test

On one computer on the LAN, open PowerShell in the source directory with Go 1.24 or later and run:

```powershell
go run . -bind 0.0.0.0 -no-open
```

Everyone opens the printed **LAN link**. The Go process serves the site and runs the match. If Windows Firewall prompts for access, allow it on the **Private** network. LAN play requires no router port forwarding.

For a self-hosted game server, use `-data-dir` or `YARD_DATA_DIR` to keep stashes in a persistent directory.

## Legacy browser-hosted LAN build for GitHub Pages

Deploy one instance of the Go signaling relay behind HTTPS. Configure the GitHub Pages origin, without the repository path. If your HTTPS reverse proxy forwards requests, have it overwrite `X-Real-IP` with the original client address and pass the actual proxy CIDR via `-signal-trusted-proxy`. The relay uses the public IPv4 address or IPv6 LAN prefix to distinguish networks that reuse the same private address. Hosting and joining should reach the relay through the same address family.

```sh
go build -trimpath -o bounty-yard .
./bounty-yard -bind 0.0.0.0 -no-open -signal-only -signal-origin https://joalchake.github.io
```

From the source checkout, build the static files into your `player` checkout. Replace the example with your HTTPS relay origin.

```powershell
.\build-browser.ps1 -PagesDir ..\bounty-fps-game -SignalOrigin 'https://relay.example.com'
git -C ..\bounty-fps-game add -- app.js index.html maps.json scene.js yard.css frontier.json lan.js lan-config.js game.wasm wasm_exec.js
git -C ..\bounty-fps-game commit -m "Add browser-hosted LAN matches"
git -C ..\bounty-fps-game push origin player
```

In GitHub, set **Settings → Pages → Deploy from a branch → player → / (root)**. During play, the relay exchanges connection details only. Friends use the website without installing a host program. WebRTC uses local candidates, so networks that block direct connections between devices cannot use a relay as a gameplay fallback.

Browser-hosted stashes are saved on the host's browser under each player's profile. Using a different host's browser gives you that host's stash. Clearing either browser's site data can remove access to the profile or its stash.
