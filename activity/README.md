# Refrain for Discord Activities

Drop a few MP3s into a folder, open Refrain and pick a song. The first pick starts playing. Everything after that goes into **Up next**. Anyone in the Activity can pause, seek or skip. Volume stays on your device.

Only people who open the Activity hear the music. If Discord blocks autoplay, tap **Enable sound** to join at the current position.

## Try it with two tabs

Run these commands from the repository root with Go 1.26 and Node 24. Put MP3s you have permission to share in `music/` first.

```sh
npm --prefix activity ci
npm --prefix activity run build
REFRAIN_ACTIVITY_DIR="$PWD/music" go run ./cmd/activity -dev
```

Open [the preview](http://127.0.0.1:3333) twice. Start a track in one tab, then seek in the other. Both tabs share a preview room. The preview only listens on loopback and skips Discord verification. Keep it off public tunnels.

## Run inside Discord

1. Enable Activities and **Proxy Authentication** for your app in the [Discord Developer Portal](https://discord.com/developers/applications). This build uses [signed proxy headers](https://docs.discord.com/developers/activities/development-guides/multiplayer-experience#validating-proxy-request-headers). If your app doesn't have that beta setting, the production server will reject unsigned requests.
2. Copy the application ID and hex public key from General Information. Export them as `DISCORD_APPLICATION_ID` and `DISCORD_PUBLIC_KEY`. You don't need a bot token, OAuth secret, Lavalink node, or voice permissions.
3. Start one server from the repo root after building the web client above.

```sh
REFRAIN_ACTIVITY_DIR="$PWD/music" go run ./cmd/activity
```

The default listen address is `:3333`. Set `REFRAIN_ACTIVITY_ADDRESS=127.0.0.1:3333` when your reverse proxy runs on the same host.

For Docker, the image builds the client too. Give user 65534 read access to the mounted folder.

```sh
docker build -f activity/Dockerfile -t refrain-activity .
docker run --rm -p 127.0.0.1:3333:3333 \
  -e DISCORD_APPLICATION_ID -e DISCORD_PUBLIC_KEY \
  -v "$PWD/music:/music:ro" refrain-activity
```

4. Put the server behind HTTPS. Map the Activity root `/` to that host in [URL Mappings](https://docs.discord.com/developers/activities/development-guides/networking). Forward the signature, timestamp, Discord proxy payload and Range headers. Keep caching off for `/api/*`.
5. Launch from the App Launcher in a Discord channel. Join with a second account. Check that a late join starts mid-song, a seek moves both listeners, and only one listener's volume changes. Repeat on mobile. A 401 means the signed request is missing, expired, invalid or lacks a channel. Relaunch after expiry.

## What the server shares

Every verified channel can browse and retrieve the same library. Use a dedicated read-only directory. Subscribers receive the original MP3 bytes including any embedded tags. Files are indexed at startup. Restart and reopen the Activity after changing the library. The current probe accepts MPEG-1 Layer III files and estimates some durations, so an unusual VBR file can end a little early or late.

The server checks Discord's signature, application ID, user, channel and expiry on each API request. The SDK's instance ID separates queues within the signed channel. The instance ID is client supplied, so it isn't a separate membership check. This build supports channel launches only. Rooms live in memory, hold up to 100 songs and expire after 30 minutes without requests. Restarting clears the queue.

## Audio pipeline audit

In the original node, [the resolver](../internal/source/resolver.go) selects a playable recording. [The deck](../internal/player/deck.go) opens it and decodes PCM. [The player](../internal/player/player.go) mixes and filters frames. [The voice sender](../internal/voice/sender.go) pulls a frame every 20 ms, encodes Opus, sends it over Discord voice and calls `Sent` to advance the wire clock. Without the sender, that clock has no packets to measure.

The [Activity server](../internal/activity/server.go) reuses the [local source](../internal/source/files/local.go) for metadata and file access. Each browser requests byte ranges from `/api/audio/{id}` and plays them through its own audio element. Only server-indexed IDs are accepted. The node's private API, remote providers, effects and two-deck mixer aren't part of this path.

[The room clock](../internal/activity/room.go) advances on the server. The [client](web/app.js) polls once a second, estimates transport delay using half the round trip, and corrects drift above 350 ms. Controls can take about one polling interval to reach other listeners. Background throttling and network stalls can increase that delay.

## Tests

```sh
go test -race ./...
cd activity
npx playwright install chromium
npm test
```

The browser tests use FFmpeg to generate temporary test tones. They exercise two browser contexts and simulate Discord's READY message. The Go tests check signatures, room isolation, queue timing and ranged reads. A live Discord run is still needed to check proxy forwarding and device audio behavior.
