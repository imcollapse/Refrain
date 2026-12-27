![Refrain](assets/banner.svg)

I started this fork because I wanted to pick the next song with friends without filling chat with commands.

**[Open the Discord Activity setup](activity/README.md)** to run a shared queue. Each listener plays the audio inside Discord. Queue MP3s from disk, an HTTPS catalog or an OpenSubsonic playlist. Play, pause and seek together over WebSockets, without a voice bot.

[Import your Apple Music and Spotify playlists](activity/README.md#bring-in-apple-music-and-spotify-metadata) to match song details to your library. Refrain marks missing recordings and can switch to a backup copy if a stream fails.

## Running a voice node

If you already have a bot, you can use Refrain on its own. Your bot keeps the queue and decides who can skip. Refrain joins voice, streams the track, and sends playback updates over a WebSocket.

### Two things worth trying first

- **For a progress bar or live lyrics**, wait for `TrackAudibleEvent`. A track can start loading well before the first packet goes out. [How timing works](#the-wire-clock)
- **For a crossfade**, load the next song on deck B while deck A is playing. You can schedule the transition ahead of time, so your bot doesn't have to send a request on the beat. [Mixing](#mixing)

[Configuration](#configuration) · [Sources](#sources) · [API](#api) · [Architecture](#architecture)

## Voice node quick start

### Docker

```sh
git clone https://github.com/imcollapse/Refrain.git
cd Refrain
cp .env.example .env
```

Set `REFRAIN_PASSWORD` in `.env` to a long random string. Use the same password in your bot's Lavalink v4 client.

```sh
docker build -t refrain .
docker run --env-file .env -p 127.0.0.1:2333:2333 refrain
```

This keeps the node on localhost. To check it from another terminal, replace the placeholder below with your node password.

```sh
curl -H "Authorization: YOUR_NODE_PASSWORD" http://127.0.0.1:2333/v4/info
```

### From source

Production builds need **Linux, cgo, libopus and libdave**:

```bash
sh libdave_install.sh v1.1.0
export PKG_CONFIG_PATH=$HOME/.local/lib/pkgconfig
go build -tags native,nolibopusfile -o refrain ./cmd/refrain
REFRAIN_PASSWORD=change-me ./refrain
```

Get `libdave_install.sh` from [godave](https://github.com/disgoorg/godave/tree/master/scripts).

A build without the `native` tag has no voice support. Refrain refuses to start that way unless `REFRAIN_ALLOW_NO_VOICE=true` is set, which is useful for developing search or analysis on Windows or macOS.

```bash
go test ./...
```

## Configuration

See [`.env.example`](.env.example) for the full list of settings.

**Coming from Cadence?** Your existing `CADENCE_*` variables still work. If you set both names, `REFRAIN_*` wins. The v4 session endpoint accepts both `refrainEvents` and `cadenceEvents`. Update Prometheus queries from `cadence_` to `refrain_`.

| Variable | Default | Description |
| --- | --- | --- |
| `REFRAIN_PASSWORD` | **required** | Shared secret for every request. `youshallnotpass` is refused. |
| `REFRAIN_ADDRESS` | `0.0.0.0:2333` | Listen address |
| `REFRAIN_BUFFER_MS` | `10000` | Decoded audio buffered per deck (1 000–60 000) |
| `REFRAIN_BITRATE` | `96000` | Default Opus bitrate when the bot doesn't send one |
| `REFRAIN_PLAYOUT_DELAY_MS` | `0` | Measured delay from Discord receiving audio to listeners hearing it, added to `audibleAt` |
| `REFRAIN_PAUSE_FADE_MS` | `0` | Fade out on pause and back in on resume (0–2000). `0` pauses instantly |
| `REFRAIN_RESUME_TIMEOUT_SECONDS` | `300` | How long players survive a disconnected client (when resuming is enabled) |
| `REFRAIN_UPDATE_INTERVAL_MS` | `1000` | `playerUpdate` interval while playing (min 250) |
| `REFRAIN_SEARCH_ORDER` | `applemusic,spotify,deezer` | What plain-text searches query, in order |
| `REFRAIN_ANALYSIS_WORKERS` / `_QUEUE` | `2` / `32` | Offline analysis concurrency and queue bound |
| `REFRAIN_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `REFRAIN_AUDIO_CACHE_DIR` | off | Directory for the disk audio cache. Unset disables it |
| `REFRAIN_AUDIO_CACHE_GB` | `20` | Disk cache size cap (1–1000). Least recently played tracks are removed first |
| `REFRAIN_NORMALIZE` | `true` | Level every track to the same loudness, from its analysis |
| `REFRAIN_NORMALIZE_LUFS` | `-14` | Loudness target for levelling (−30 to −5) |
| `REFRAIN_STATE_FILE` | off | Where to save sessions on shutdown so a restart resumes playback where it stopped |
| `DEEZER_ARL` | | Deezer account session for full-length streams. List several, comma-separated, and a rejected or refusing account is skipped for the next. Can also be replaced on a running node with `POST /v1/deezer/arl` |
| `DEEZER_LOGIN` | | Deezer `email:password` (comma-separated for several). The node mints its own ARL from the credentials and re-logs-in to refresh it whenever the account is rejected, via Deezer's mobile login gateway — works from a plain datacenter IP, no proxy or browser needed |
| `DEEZER_ARL_ROTATION` | `failover` | Which listed account each stream starts with: `failover` (first working one), `round-robin` or `random`. The others stay as fallbacks |
| `DEEZER_MASTER_KEY` | | 16-byte key for Deezer's `BF_CBC_STRIPE` stream cipher. Without it nothing plays |
| `DEEZER_HIGH_QUALITY` | `true` | Prefer 128 kbps MP3 over 64 kbps |
| `SPOTIFY_CLIENT_ID` / `_SECRET` | | Spotify Web API credentials (metadata only) |
| `APPLE_MUSIC_TOKEN` | scraped | Optional fixed developer token |
| `APPLE_MUSIC_STOREFRONT` | `us` | Catalog storefront |
| `SOUNDCLOUD_ENABLED` | `true` | Use SoundCloud when Deezer has no match |
| `SOUNDCLOUD_CLIENT_ID` | scraped | Optional fixed SoundCloud client id |
| `DEEZER_PROXY`, `SPOTIFY_PROXY`, `APPLE_MUSIC_PROXY`, `SOUNDCLOUD_PROXY` | | Per-source HTTP proxy; a failed proxy falls back to direct for 60 s |
| `REFRAIN_LOCAL_DIR` | off | Directory of MP3 files to play with `local:` and search with `localsearch:` |
| `REFRAIN_HTTP_HOSTS` | off | Hosts MP3 links may be played from, e.g. `cdn.discordapp.com`. Subdomains count, `*` allows any public host |

## Sources

| Source | Search prefix | Links | Plays audio |
| --- | --- | --- | --- |
| **Deezer** | `dzsearch:` / `dzisrc:` | tracks, albums, playlists, artists, short links | |
| **Apple Music** | `amsearch:` | songs, albums, playlists, artists | Mirrored to Deezer |
| **Spotify** | `spsearch:` | tracks, albums, playlists, `spotify:` URIs, short links | Mirrored to Deezer |
| **SoundCloud** | `scsearch:` | tracks, sets, short links | fallback, used only when Deezer has no match |
| **Local files** | `localsearch:` | `local:<path>`, `file://` paths inside `REFRAIN_LOCAL_DIR` | MP3 |
| **HTTP** | | direct MP3 links on a host in `REFRAIN_HTTP_HOSTS` | MP3 |

**Your own files.** Local files and HTTP links play as they are, without mirroring. Title, artist and album come from the file's ID3 tags (the file name when there are none), and the length from its Xing header or its size. Only MPEG-1 Layer III MP3 plays. A local path is relative to `REFRAIN_LOCAL_DIR`, so the same track only plays on nodes that have the file. HTTP links never reach private, loopback or link-local addresses, and a redirect must stay on an allowed host. A Discord attachment link stops working once Discord expires it.

**How mirroring works.** When a Spotify or Apple track plays, Refrain takes its **ISRC**, the unique ID of a recording, and looks up that exact recording on Deezer. If there's no ISRC match, it falls back to a scored text search. That search penalizes remixes, live versions, sped-up versions and anything else that differs from what was requested, and rejects candidates whose length is off by more than 5 seconds. Matches are cached for 14 days and concurrent lookups are de-duplicated, so a song is resolved once.

**Spotify playlists** load up to 1,000 tracks. Spotify only serves public, user-made playlists to third-party apps, so its own editorial and personalised playlists (Today's Top Hits, Discover Weekly, Daily Mix) and private playlists return "not found".

Encoded tracks are plain base64url JSON, so **any Refrain node can play any track**, no matter which node resolved it.

## API

All routes require `Authorization: <REFRAIN_PASSWORD>`. The shape follows Lavalink v4 closely, under `/v1`.

**Drop-in Lavalink v4.** Refrain also speaks Lavalink's own v4 protocol (`/v4/websocket`, `/v4/loadtracks`, `/v4/sessions/…`, `/version`), so an existing bot using a Lavalink client such as `lavalink-client` can point at Refrain without code changes. On v4 connections only Lavalink's standard events are sent. To also receive Refrain's extras (`TrackAudibleEvent`, mix events, stalls), send `PATCH /v4/sessions/{id} {"refrainEvents": true}` after checking that `/v4/info` reports `"wireClock": true`.

### WebSocket

`GET /v1/websocket` with headers `User-Id` (your bot's ID) and `Client-Name`. To resume a session, also send `Session-Id`.

```json
{ "op": "ready", "sessionId": "8e1f0c2a9b7d4e61", "resumed": false }
```

| Op | When |
| --- | --- |
| `ready` | Right after connecting |
| `playerUpdate` | Every `REFRAIN_UPDATE_INTERVAL_MS` while playing, and immediately after every event |
| `event` | See [Events](#events) |

### REST

| Method | Route | Description |
| --- | --- | --- |
| `GET` | `/v1/info` | Version, sources, filters, and whether DAVE is available |
| `GET` | `/v1/stats` | Players, sessions, uptime, analysis queue |
| `GET` | `/v1/clock` | Node time, for clock sync |
| `GET` | `/metrics` | Prometheus exposition |
| `GET` | `/v1/loadtracks?identifier=` | Resolve a link, a prefixed search, an ISRC or plain text |
| `GET` | `/v1/decodetrack?encodedTrack=` | Decode one track |
| `POST` | `/v1/decodetracks` | Decode many tracks |
| `POST` | `/v1/prefetch` (also `/v4/prefetch`) | `{ "tracks": ["…"] }` (up to 10). Preload the start of upcoming tracks so they play instantly |
| `PATCH` | `/v1/sessions/{session}` | `{ "resuming": true, "timeout": 300 }` |
| `GET` | `/v1/sessions/{session}/players` | All players |
| `GET` / `PATCH` / `DELETE` | `/v1/sessions/{session}/players/{guild}` | Read, update or destroy a player |
| `POST` | `…/players/{guild}/mix/deckb` | Pre-load the incoming track |
| `POST` | `…/players/{guild}/mix/crossfade` | Start or arm a transition |
| `DELETE` | `…/players/{guild}/mix` | Cancel an armed transition |
| `GET` | `/v1/mix/analysis/{source}/{identifier}` | A finished fingerprint |
| `POST` | `/v1/mix/analyze` | Queue offline analysis of a track |

#### Updating a player

```json
PATCH /v1/sessions/{session}/players/{guild}?noReplace=false
{
  "track":   { "encoded": "eyJzb3VyY2UiOiJkZWV6ZXIi..." },
  "position": 0,
  "paused":   false,
  "volume":   100,
  "filters":  { "timescale": { "speed": 1.1, "pitch": 1, "rate": 1 } },
  "voice":    { "token": "…", "endpoint": "c-dfw09.discord.media:443", "sessionId": "…", "channelId": "…", "bitrate": 128000 },
  "analyze":  true
}
```

Send `"track": { "encoded": null }` to stop. Two more fields work on both `/v1` and `/v4`: `"bitrate": 128000` sets the Opus bitrate (16–384 kbps) and is remembered across voice updates, and `"nextTrack": { "encoded": "…" }` preloads the next track so it starts on the exact frame the current one ends (`{ "encoded": null }` clears it). The voice and track updates can arrive in **any order**. A track sent before voice simply waits, without its clock moving.

#### Filters

`filters` takes Lavalink's shapes (`equalizer`, `timescale`, `karaoke`, `lowPass`, `tremolo`, `vibrato`, `rotation`) plus one of Refrain's own:

```json
"filters": { "reverb": { "mix": 0.3, "room": 0.85, "damping": 0.4 } }
```

`reverb` is a Freeverb (8 combs and 4 all-passes per channel, tuned for 48 kHz); every value is 0–1. It is listed in `/v4/info` `filters`, so `lavalink-client` passes it through unchanged.

**Changes are smooth.** A new `filters` value never switches on the next frame. Equalizer gains, pitch and speed glide to their targets (about 0.5 s), and effects that turn on or off crossfade in and out, keeping their last settings while they fade. Nightcore sweeps up instead of snapping, and toggling reverb never clicks.

### Events

Every event carries `guildId`, the `track`, and an `instance` counter, so your bot can ignore events from a track it has already replaced.

| Event | Meaning |
| --- | --- |
| `TrackLoadingEvent` | Accepted, now resolving (mirror lookup, stream URL) |
| `TrackStartEvent` | Decoding has begun |
| `TrackAudibleEvent` | **The first packet left the socket.** Carries `positionMs`, `sentAt` and `audibleAt`. Anchor lyrics here. |
| `TrackEndEvent` | `reason`: `finished`, `loadFailed`, `stopped`, `replaced` or `cleanup` |
| `TrackExceptionEvent` | `exception{severity, message, cause, source}`, where severity is `common`, `suspicious` or `fault` |
| `TrackStuckEvent` | No audio for 10 s while not finished |
| `MixArmedEvent` / `MixStartedEvent` / `MixPromotedEvent` / `MixDroppedEvent` | The crossfade lifecycle |
| `SendStallEvent` | The send loop fell behind schedule by `stallMs` |
| `PositionEvent` | A seek moved the clock |
| `WebSocketClosedEvent` | The voice gateway closed (`code`, `reason`, `terminal`) |

## The wire clock

Refrain measures playback position when it sends audio to Discord. The decoder can be several seconds ahead.

```
decode ─► resample ─► time-stretch ─► effects ─► mix ─► opus ─► DAVE ─► AEAD ─► UDP
                                                                                 │
                                                       position + sentAt stamped here
```

- The sender pulls **one** 20 ms frame per tick and writes it straight to the socket. There's no queue after it to drift.
- Every frame carries its exact source position through resampling and time-stretching, so positions stay correct under nightcore, vaporwave or an automix tempo ramp.
- `playerUpdate.state.player` includes an anchor (`anchorMs`, `anchorSentAt`, `anchorAudibleAt`, `rate`, `sounding`). Compute the live position as:

  ```
  position = anchorMs + (clientNow - offset - anchorSentAt) * rate
  ```

  `offset` comes from an NTP-style exchange with `GET /v1/clock`.
- Set `REFRAIN_PLAYOUT_DELAY_MS` to the measured gap between Discord receiving audio and listeners hearing it.

## Instant starts

Refrain keeps the first ~12 seconds of upcoming tracks ready, so pressing play doesn't wait on Deezer.

- `loadtracks` preloads its first result, so the usual "search, then play" flow starts from memory.
- Send the next tracks in your queue to `POST /v1/prefetch` and they'll start just as fast.
- On play, a preloaded track starts decoding immediately while the rest is fetched in the background. A track that wasn't preloaded plays the normal way.
- `refrain_prefetch_total{outcome}` on `/metrics` counts `queued`, `hit`, `miss`, `failed` and `dropped`.
- **Disk cache.** With `REFRAIN_AUDIO_CACHE_DIR` set, a track played a second time within 7 days, in any server, is saved to disk as it plays. From then on it starts and seeks with no Deezer requests at all. Only complete downloads are kept, and the cache never grows past `REFRAIN_AUDIO_CACHE_GB`. See `refrain_audio_cache_total{outcome}`, `refrain_audio_cache_bytes` and `refrain_audio_cache_files`.
- **Seeks** of 10 seconds or more fetch from the target with one range request, or read the disk cache with none, and stay frame-accurate. `refrain_seek_total{outcome}` counts `range`, `disk` and `fallback` (a full stream, for a track whose layout cannot be proven). `refrain_cdn_range_ignored_total` counts range requests the CDN answered with the whole file.
- **Fallback source.** `refrain_fallback_total{kind}` counts searches (`search`) and Spotify/Apple mirrors (`mirror`) that SoundCloud answered because Deezer had nothing.
- **Deezer accounts.** `refrain_deezer_up` is `1` while a Deezer account can stream and `0` once every account is rejected (an error is logged on that transition and an info line on recovery, so a dead node is alertable instead of silent). `refrain_deezer_accounts_total{outcome}` counts `rejected`, `switched` (served by a later account), and — when `DEEZER_LOGIN` is set — `refreshed` and `refresh_failed` as the node re-logs-in to renew its ARL.

## Mixing

```
deck A ─► bass / sweep DSP ─┐
                            ├─► equal-power crossfade ─► volume ─► out
deck B ─► bass / sweep DSP ─┘        (armed at a downbeat on deck A)
```

1. `POST …/mix/deckb` loads and pre-buffers the next track, starting from any position (for example, past its intro).
2. `POST …/mix/crossfade` with `atPositionMs` arms the transition. It starts on the exact frame where deck A crosses that cue.
3. A `profile` describes the transition: `bassSwapAt`, `bassSwapRamp`, and high-pass sweeps on either deck. `tempoRatio` beat-matches deck B, which then glides back to its natural speed over 11 s. `gainRatio` matches loudness.
4. When the fade completes, deck B is promoted and `MixPromotedEvent`, `TrackEndEvent{replaced}` and `TrackStartEvent` are emitted.

The node makes no musical decisions. The planner in your bot chooses what to mix and how, and Refrain executes it to the frame.

## Discord voice

- Voice gateway **v8** with `seq_ack` heartbeats and resume. Reconnects use exponential backoff and resume when they can, so audio keeps flowing through gateway blips.
- **DAVE** through `libdave`, including MLS commits, welcomes, proposals and protocol transitions. When a call negotiates E2EE, audio is *held*, never sent unencrypted, until the epoch is ready; a hold that lasts 15 s restarts the voice session. Calls Discord runs without E2EE (DAVE protocol 0) play straight away.
- Transport encryption is `aead_aes256_gcm_rtpsize`, falling back to `aead_xchacha20_poly1305_rtpsize`. The deprecated modes are never offered.
- One Opus encoder, sender, UDP socket and DAVE session per connection, torn down together. A voice update with the same session is ignored. A new one closes the old connection and waits for its sender to exit before dialing.

## Architecture

```
cmd/refrain            entry point, wiring, graceful shutdown
internal/api           REST + WebSocket server
internal/session       client sessions, resume, per-guild players and voice
internal/player        decks, crossfades, events, the wire clock
internal/voice         Discord voice gateway, DAVE, UDP, RTP, AEAD, send loop
internal/audio         PCM format, resampler, WSOLA stretcher, biquads, deck DSP
internal/codec         Opus encoder (libopus), MP3 / PCM decoders
internal/source        track model, resolver, mirroring, match scoring
internal/source/*      deezer, soundcloud, spotify, applemusic
internal/lavalink      Lavalink v4 protocol compatibility
internal/analysis      tempo, key, meter, phrases, structure, loudness, vocals
internal/httpx         per-source HTTP clients with proxy failover and dead-connection retry
internal/cache         bounded TTL LRU
internal/audiocache    bounded on-disk cache of repeat-played tracks
internal/config        environment configuration
internal/metrics       Prometheus exposition
```

## Credits

Refrain is a fork of [Cadence](https://github.com/relateful/Cadence), originally built for greed. The original copyright notice is in the [MIT license](LICENSE).

Refrain builds on [godave](https://github.com/disgoorg/godave) and Discord's [libdave](https://github.com/discord/libdave) (Apache-2.0 / MIT), [hraban/opus](https://github.com/hraban/opus) (MIT), [go-mp3](https://github.com/hajimehoshi/go-mp3) (Apache-2.0) and [coder/websocket](https://github.com/coder/websocket) (ISC). The voice protocol work was cross-checked against [disgo](https://github.com/disgoorg/disgo).
