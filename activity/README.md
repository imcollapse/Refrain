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

## Bring in Apple Music and Spotify metadata

I keep the audio and the track details separate. A playlist tells Refrain what to call a song. A file in the shared library gives it something to play.

For a setup without a streaming subscription, put your own shareable MP3s in `music/` and exports of your own playlists in `metadata/`. Both folders are ignored by Git. Run from the repository root after building the Activity.

```sh
REFRAIN_ACTIVITY_DIR="$PWD/music" REFRAIN_METADATA_DIR="$PWD/metadata" go run ./cmd/activity -dev
```

For Docker, mount the folder using `-v "$PWD/metadata:/metadata:ro" -e REFRAIN_METADATA_DIR=/metadata`. Restart the server when you change files. The metadata folder is optional.

| Source | What to put in the folder |
| --- | --- |
| Apple Music | A [playlist export](https://support.apple.com/guide/music/save-a-copy-of-your-playlists-mus27cd5060f/mac) in XML or tab-separated text with English column names. |
| Spotify | Just the `Playlist*.json` files from your [account data](https://support.spotify.com/us/article/understanding-your-data/), or a track CSV with a Spotify track URI. Don't copy your full account archive. |
| Other catalogs | A UTF-8 CSV with `Title` and `Artist`. Add `Provider`, `Album`, `ISRC`, `DurationMs` and a public `URL` when you have them. |

Use one dedicated folder. Refrain scans its top level and combines the track lists into one searchable catalog. Every verified listener can see the imported song details and public links, including unmatched titles. Playlist descriptions, account information and local file paths stay out of the catalog.

For example, this CSV links an existing recording to a public page.

```csv
Title,Artist,Album,Provider,DurationMs,URL
Sound check,Studio,Session,Studio,24000,https://example.org/tracks/check
```

Search accepts Spotify track URLs and URIs, Apple Music song and album links with a song ID, Deezer, SoundCloud, YouTube and YouTube Music links, and other exact public HTTPS links. The link must already be in the catalog. Apple XML can supply a store ID and Spotify JSON can supply a track URI. Add a CSV row for missing links. Refrain doesn't scrape links or use a streaming service's API as a source of metadata for another service's audio.

### How a song gets matched

Refrain looks for a recording ID (ISRC), then a public link, then a unique artist and title. It checks the album for name matches and allows a duration difference of 1.5 seconds when both durations are known. Version labels stay in the name. If a local MP3 lacks artist tags, name it `Artist - Title.mp3`. Apple Music takes precedence for display names, followed by Spotify. The audio file sets the playback duration.

**No audio** means the recording is missing or ambiguous. You can find the title in search but can't queue it until you supply a matching file. Exporting a playlist doesn't include the audio or give you permission to share it.

### Backup audio

To keep playback going when a server goes down, give the same recording the same ISRC in multiple sources. Refrain reads the MP3 TSRC tag, the HTTPS manifest's `isrc` field and the first ISRC from OpenSubsonic. It prefers local files, then HTTPS, then OpenSubsonic. A second copy must have the same valid recording ID and a duration within 1.5 seconds.

On a load error or an eight-second stall, the affected listener tries the next copy at the current room position. Other listeners keep playing. If all copies fail, **Retry audio** starts with the preferred source again.

## Connect a library

You can combine the three sources below. Refrain loads the catalog at startup. Use files you're allowed to share with everyone who can launch the Activity. Keep keys and private URLs on the server.

| Source | Configuration |
| --- | --- |
| Local MP3s | Set `REFRAIN_ACTIVITY_DIR` to a folder as in the preview. |
| HTTPS MP3s | Set `REFRAIN_ACTIVITY_MANIFEST` to the path of a JSON file on the server. |
| OpenSubsonic | Set `REFRAIN_SUBSONIC_URL`, `REFRAIN_SUBSONIC_API_KEY` and `REFRAIN_SUBSONIC_PLAYLIST`. |

For a remote-only setup, leave `REFRAIN_ACTIVITY_DIR` unset. With Docker, override the image default with `-e REFRAIN_ACTIVITY_DIR=`. Pass the relevant environment variables to the container and mount any manifest read-only.

### HTTPS catalog

For a file you host yourself, an entry in `music/catalog.json` looks like this.

```json
[
  {
    "title": "Sound check",
    "artist": "Studio",
    "durationMs": 24000,
    "url": "https://media.example.org/check.mp3",
    "links": ["https://example.org/tracks/check"]
  }
]
```

Replace the example URLs and duration with your own. Each URL should point straight to a seekable MP3 over HTTPS. The server rejects redirects. It forwards single byte ranges to the host so a listener joining halfway through can start there. Keep the duration accurate, since the room uses it to decide when to change tracks.

The optional `links` field lists **public** share links for that recording. For instance, paste a Spotify track link you've added here into search and Refrain finds your hosted copy. Search recognizes common track URL formats and keeps Apple Music's `i` song ID. It doesn't fetch audio from the pasted link. Every listener can read the aliases. Keep signed links in `url` only.

```sh
REFRAIN_ACTIVITY_MANIFEST="$PWD/music/catalog.json" go run ./cmd/activity -dev
```

### OpenSubsonic playlist

Use the HTTPS server base URL without `/rest`, the playlist ID and a dedicated key from a library that supports [API key authentication](https://opensubsonic.github.io/docs/extensions/apikeyauth/). Supply the key through the server environment. Make sure upstream access logs redact the `apiKey` query parameter.

```sh
export REFRAIN_SUBSONIC_URL=https://library.example.org
export REFRAIN_SUBSONIC_PLAYLIST=shared-playlist-id
# Set REFRAIN_SUBSONIC_API_KEY in the environment first.
go run ./cmd/activity -dev
```

Refrain reads [getPlaylist](https://opensubsonic.github.io/docs/endpoints/getplaylist/) and requests the original MP3 through [stream](https://opensubsonic.github.io/docs/endpoints/stream/). It skips other formats and entries without a usable duration. If the playlist is unavailable at launch, Refrain starts with any other playable sources and logs a warning. Playback goes through Refrain so the API key stays off listeners' devices.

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

4. Put the server behind HTTPS. Map the Activity root `/` to that host in [URL Mappings](https://docs.discord.com/developers/activities/development-guides/networking). Forward the signature, timestamp, Discord proxy payload and Range headers. Allow WebSocket upgrades on `/api/room/{instance}/live` and pass the same signed headers on the upgrade. Keep caching off for `/api/*`.
5. Launch from the App Launcher in a Discord channel. Join with a second account. Check that a late join starts mid-song, a seek moves both listeners, and only one listener's volume changes. Repeat on mobile. A 401 means the signed request is missing, expired, invalid or lacks a channel. Relaunch after expiry.

## What the server shares

Every verified channel can browse and retrieve the same library. Use a dedicated read-only directory. Subscribers receive the original MP3 bytes including any embedded tags. Files are indexed at startup. Restart and reopen the Activity after changing the library. The current probe accepts MPEG-1 Layer III files and estimates some durations, so an unusual VBR file can end a little early or late.

The server checks Discord's signature, application ID, user, channel and expiry on each API request. The SDK's instance ID separates queues within the signed channel. The instance ID is client supplied, so it isn't a separate membership check. This build supports channel launches only. Rooms live in memory, hold up to 100 songs and expire after 30 minutes without requests. Restarting clears the queue.

## Audio pipeline audit

In the original node, [the resolver](../internal/source/resolver.go) selects a playable recording. [The deck](../internal/player/deck.go) opens it and decodes PCM. [The player](../internal/player/player.go) mixes and filters frames. [The voice sender](../internal/voice/sender.go) pulls a frame every 20 ms, encodes Opus, sends it over Discord voice and calls `Sent` to advance the wire clock. Without the sender, that clock has no packets to measure.

The [Activity server](../internal/activity/server.go) reuses the [local source](../internal/source/files/local.go) for metadata and file access. Each browser requests byte ranges from `/api/audio/{id}` and plays them through its own audio element. Only server-indexed IDs are accepted. The node's private API, remote providers, effects and two-deck mixer aren't part of this path.

## Live synchronization

[The room clock](../internal/activity/room.go) advances on the server. The [WebSocket](../internal/activity/live.go) pushes changes and track boundaries immediately, plus a snapshot every five seconds. Commands still use HTTP. The player ignores late snapshots by revision, and reloads after a server restart because track IDs may have changed.

The [client](web/app.js) estimates server time from recent low-latency round trips. It corrects small drifts above 60 ms by adjusting playback speed by 2% and seeks for offsets over 250 ms. These are correction thresholds. Actual sync depends on network latency, background throttling and the audio device.

**Live** counts connected sockets, including additional tabs. When the socket drops, the player switches to one-second polling and retries with backoff. If all updates stop for 13 seconds it pauses until the room responds. The socket closes when its signed Discord ticket expires.

## Tests

```sh
go test -race ./...
cd activity
npx playwright install chromium
npm test
```

The browser tests use FFmpeg to generate temporary test tones. They exercise two browser contexts, simulate Discord's READY message and force a failed first copy to check recovery. The Go tests verify signed WebSocket joins, room isolation, timeline updates and ranged playback against a mock HTTPS library. A live Discord run is still needed to check proxy forwarding and device audio behavior.
