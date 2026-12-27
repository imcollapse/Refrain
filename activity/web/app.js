import { DiscordSDK } from "@discord/embedded-app-sdk";

const $ = id => document.getElementById(id);
const audio = $("audio");
const seek = $("seek");
const listen = $("listen");
let tracks, endpoint, state, sampledAt, timer;
let dragging = false;
let pending = Promise.resolve();

function time(ms) {
  const seconds = Math.floor(ms / 1000);
  return Math.floor(seconds / 60) + ":" + String(seconds % 60).padStart(2, "0");
}

async function request(path, command) {
  const response = await fetch(path, {
    signal: AbortSignal.timeout(8000),
    ...(command && {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(command)
    })
  });
  if (!response.ok) throw new Error((await response.text()).slice(0, 160));
  return response.json();
}

function row(track, id) {
  const item = document.createElement("div");
  item.className = "row";
  const details = document.createElement("div");
  const title = document.createElement("b");
  const artist = document.createElement("small");
  const length = document.createElement("small");
  title.textContent = track.title;
  artist.textContent = [track.artist, track.album, ...(track.metadata || [track.source])].filter(Boolean).join(" · ");
  length.textContent = track.missing ? "No audio" : time(track.duration);
  details.append(title, artist);
  item.append(details, length);
  if (id !== undefined && !track.missing) {
    const add = document.createElement("button");
    add.textContent = "+";
    add.setAttribute("aria-label", "Add " + track.title);
    add.onclick = () => update({ op: "add", id });
    item.append(add);
  }
  return item;
}

// Normalize public recording links only. Search never requests a pasted URL.
function canonicalLink(value) {
  if (value.startsWith("spotify:track:")) return value;
  if (!value.startsWith("https://")) return null;
  try {
    const url = new URL(value);
    const host = url.hostname.replace(/^www\./, "");
    const parts = url.pathname.split("/").filter(Boolean);
    const last = parts.at(-1);
    if (host === "open.spotify.com" && parts.at(-2) === "track")
      return "spotify:track:" + last;
    if (host === "music.apple.com" || host === "beta.music.apple.com") {
      const song = url.searchParams.get("i") || (parts.includes("song") && last);
      if (song) return "apple:song:" + song;
    }
    if (host === "deezer.com" && parts.at(-2) === "track") return "deezer:" + last;
    if (host === "soundcloud.com" || host === "m.soundcloud.com") return "sc:" + parts.join("/");
    if (host === "youtu.be") return "yt:" + last;
    if (["youtube.com", "music.youtube.com", "m.youtube.com"].includes(host) && url.searchParams.has("v"))
      return "yt:" + url.searchParams.get("v");
    return url.origin + url.pathname.replace(/\/$/, "") + url.search;
  } catch {
    return null;
  }
}

function sources(track) {
  return [track.source, ...(track.copies || []), ...(track.metadata || [])].filter(Boolean);
}

function filter() {
  const input = $("search").value.trim();
  const query = input.toLowerCase();
  const link = canonicalLink(input);
  const songs = [];
  tracks.forEach((track, id) => {
    if ($("source").value && !sources(track).includes($("source").value)) return;
    if (link ? track.links?.some(alias => canonicalLink(alias) === link)
      : [track.title, track.artist, track.album].join(" ").toLowerCase().includes(query))
      songs.push(row(track, id));
  });
  $("songs").replaceChildren(...(songs.length ? songs : [link ? "This link isn’t in the shared library." : "No matches."]));
}

function tab(library) {
  $("library").setAttribute("aria-pressed", library);
  $("up").setAttribute("aria-pressed", !library);
  $("songs").hidden = $("find").hidden = !library;
  $("queue").hidden = library;
}

function position() {
  return state.position + (state.paused ? 0 : performance.now() - sampledAt);
}

function align(force = false) {
  if (!state?.queue.length || !audio.readyState || (audio.seeking && !force)) return;
  const target = Math.min(position() / 1000, audio.duration);
  if (!Number.isFinite(target)) return;
  const drift = target - audio.currentTime;
  if (force || Math.abs(drift) > .25) {
    audio.playbackRate = 1;
    audio.currentTime = target;
  } else {
    // Correct small offsets gradually without skipping samples.
    audio.playbackRate = !state.paused && Math.abs(drift) > .06
      ? 1 + Math.sign(drift) * .02 : 1;
  }
}

let copy = 0;
let loadGeneration = 0;
let stalled;

function openCopy(index) {
  clearTimeout(stalled);
  loadGeneration++;
  copy = index;
  const id = state.queue[0];
  const track = tracks[id];
  listen.hidden = true;
  listen.textContent = "Enable sound";
  $("artist").textContent = [track.artist, track.album].filter(Boolean).join(" · ");
  $("origin").textContent = index ? "Backup · " + track.copies[index - 1] : track.source;
  audio.src = "/api/audio/" + id + (index ? "?copy=" + index : "");
}

function recover() {
  clearTimeout(stalled);
  const track = tracks[state?.queue[0]];
  if (!track) return;
  if (copy < (track.copies?.length || 0)) {
    openCopy(copy + 1);
    if (!state.paused) play();
  } else {
    $("origin").textContent = "Audio unavailable";
    listen.textContent = "Retry audio";
    listen.hidden = false;
  }
}

function watchStall() {
  const generation = loadGeneration;
  clearTimeout(stalled);
  stalled = setTimeout(() => {
    if (generation === loadGeneration && !state?.paused && !audio.ended &&
        audio.readyState < 3 && listen.hidden) recover();
  }, 8000);
}

async function play() {
  const generation = loadGeneration;
  listen.hidden = true;
  try {
    await audio.play();
  } catch (error) {
    if (generation !== loadGeneration || error.name === "AbortError" || audio.error) return;
    listen.hidden = false;
  }
}

function render(next, forceSeek) {
  const changed = next.sequence !== state?.sequence;
  const redraw = changed || next.queue.length !== state?.queue.length;
  const resumed = state?.paused && !next.paused;
  state = next;
  const track = tracks[next.queue[0]];
  if (redraw) {
    const upcoming = next.queue.slice(1).map(id => row(tracks[id]));
    $("queue").replaceChildren(...(upcoming.length ? upcoming : ["Nothing queued yet."]));
    $("count").textContent = upcoming.length;
  }
  if (changed) {
    dragging = false;
    listen.hidden = true;
    listen.textContent = "Enable sound";
    $("title").textContent = track?.title ?? "Pick the first song";
    $("artist").textContent = track?.artist ?? "Anyone here can add to the queue.";
    $("length").textContent = time(track?.duration ?? 0);
    $("elapsed").textContent = "0:00";
    seek.max = (track?.duration ?? 1) - 1;
    seek.value = 0;
    seek.disabled = $("restart").disabled = $("toggle").disabled = $("skip").disabled = !track;
    if (track) openCopy(0);
    else {
      clearTimeout(stalled);
      loadGeneration++;
      $("origin").textContent = "";
      audio.removeAttribute("src");
      audio.load();
    }
  }
  const playing = track && !next.paused;
  $("toggle").setAttribute("aria-label", playing ? "Pause" : "Play");
  $("icon").setAttribute("d", playing ? "M5 3h5v18H5zM14 3h5v18h-5z" : "M6 3v18L21 12z");
  if (!track) return;
  align(forceSeek || resumed);
  if (next.paused) {
    audio.pause();
    listen.hidden = true;
  } else if (audio.paused && !audio.ended && listen.hidden) {
    play();
  }
}

// Estimate the server clock against performance.now(), which doesn't jump
// when the device's wall clock changes. Prefer a recent low-latency sample.
let offsets = [];
let online = false;
let retry = 500;
let lastSeen = 0;
function accept(next, sent) {
  const now = performance.now();
  if (state && next.epoch !== state.epoch) {
    // A restart can also change the index of every file in the library.
    location.reload();
    return;
  }
  if (sent !== undefined) {
    offsets = offsets.filter(sample => now - sample.at < 60000);
    offsets.push({ at: now, rtt: now - sent, offset: next.serverTime - (now + sent) / 2 });
    offsets.sort((a, b) => a.rtt - b.rtt);
    offsets.length = Math.min(10, offsets.length);
  }
  if (state && next.revision <= state.revision) return;
  lastSeen = now;
  sampledAt = offsets.length ? Math.min(now, next.serverTime - offsets[0].offset) : now;
  $("live").textContent = online ? "Live · " + next.listeners + " connected" : "Syncing via HTTP";
  $("notice").textContent = "";
  render(next, next.seek !== state?.seek || next.paused !== state?.paused);
}

// Only commands and occasional clock samples use HTTP while the socket is live.
// Serialize commands to preserve click order. Never retry a POST automatically.
function update(command) {
  clearTimeout(timer);
  pending = pending.then(async () => {
    clearTimeout(timer);
    const sent = performance.now();
    try {
      accept(await request(endpoint, command), sent);
    } catch (error) {
      $("notice").textContent = error.message;
      if (!command && performance.now() - lastSeen > 8000) audio.pause();
    } finally {
      clearTimeout(timer);
      timer = setTimeout(() => update(), online ? 20000 : 1000);
    }
  });
  return pending;
}

function connect() {
  const url = new URL(endpoint + "/live", location.href);
  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  let socket;
  try {
    socket = new WebSocket(url);
  } catch {
    // A restrictive proxy can block upgrades entirely.
    return;
  }
  let watchdog = setTimeout(() => socket.close(), 7000);
  socket.onmessage = event => {
    clearTimeout(watchdog);
    watchdog = setTimeout(() => socket.close(), 12000);
    retry = 500;
    if (!online) {
      clearTimeout(timer);
      timer = setTimeout(() => update(), 20000);
    }
    online = true;
    accept(JSON.parse(event.data));
  };
  socket.onclose = () => {
    clearTimeout(watchdog);
    online = false;
    $("live").textContent = "Reconnecting…";
    update();
    setTimeout(connect, retry + Math.random() * 250);
    retry = Math.min(30000, retry * 2);
  };
}

function control(op, position) {
  update({ op, position, sequence: state.sequence });
}

async function start() {
  const { local, appId } = await request("/config");
  let instance = "preview";
  if (!local) {
    const sdk = new DiscordSDK(appId, { disableConsoleLogOverride: true });
    await Promise.race([sdk.ready(), new Promise((_, reject) =>
      setTimeout(() => reject(new Error("Open Refrain from Discord’s App Launcher.")), 12000))]);
    instance = sdk.instanceId;
  }
  endpoint = "/api/room/" + encodeURIComponent(instance);
  tracks = await request("/api/tracks");
  $("session").textContent = local ? "Local preview" : "Shared listening";
  const options = new Set(tracks.flatMap(sources));
  for (const source of options) $("source").add(new Option(source, source));
  $("source").hidden = options.size < 2;
  $("source").onchange = filter;
  $("search").oninput = filter;
  $("library").onclick = () => tab(true);
  $("up").onclick = () => tab(false);
  $("toggle").onclick = () => control(state.paused ? "play" : "pause");
  $("restart").onclick = () => control("seek", 0);
  $("skip").onclick = () => control("skip");
  $("volume").oninput = () => { audio.volume = $("volume").value / 100; };
  $("volume").oninput();
  seek.oninput = () => {
    dragging = true;
    $("elapsed").textContent = time(+seek.value);
  };
  seek.onchange = () => {
    dragging = false;
    control("seek", +seek.value);
  };
  seek.onpointercancel = () => { dragging = false; };
  listen.onclick = () => {
    if (listen.textContent === "Retry audio") openCopy(0);
    if (state.paused) return;
    align(true);
    play();
  };
  audio.onloadedmetadata = () => align(true);
  audio.onplaying = () => {
    clearTimeout(stalled);
    $("disc").classList.add("playing");
  };
  audio.onwaiting = watchStall;
  audio.onloadstart = watchStall;
  audio.onpause = () => $("disc").classList.remove("playing");
  audio.onerror = recover;
  audio.onended = () => update();
  audio.ontimeupdate = () => {
    if (!dragging && state?.queue.length) {
      seek.value = audio.currentTime * 1000;
      $("elapsed").textContent = time(+seek.value);
    }
  };
  document.onvisibilitychange = () => { if (!document.hidden) update(); };
  filter();
  await update();
  connect();
  setInterval(() => {
    if (performance.now() - lastSeen > 13000) {
      audio.pause();
      $("live").textContent = "Waiting for the room…";
    } else if (!audio.paused && !dragging && !document.hidden) align();
  }, 1000);
}

start().catch(error => {
  $("session").textContent = "Disconnected";
  $("notice").textContent = error.message;
});
