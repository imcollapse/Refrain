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
  artist.textContent = track.artist;
  length.textContent = time(track.duration);
  details.append(title, artist);
  item.append(details, length);
  if (id !== undefined) {
    const add = document.createElement("button");
    add.textContent = "+";
    add.setAttribute("aria-label", "Add " + track.title);
    add.onclick = () => update({ op: "add", id });
    item.append(add);
  }
  return item;
}

function filter() {
  const query = $("search").value.trim().toLowerCase();
  const songs = [];
  tracks.forEach((track, id) => {
    if ((track.title + " " + track.artist).toLowerCase().includes(query))
      songs.push(row(track, id));
  });
  $("songs").replaceChildren(...(songs.length ? songs : ["No matches."]));
}

function tab(library) {
  $("library").setAttribute("aria-pressed", library);
  $("up").setAttribute("aria-pressed", !library);
  $("songs").hidden = $("search").hidden = !library;
  $("queue").hidden = library;
}

function position() {
  return state.position + (state.paused ? 0 : performance.now() - sampledAt);
}

function align(force = false) {
  if (!state?.queue.length || !audio.readyState || (audio.seeking && !force)) return;
  const target = Math.min(position() / 1000, audio.duration);
  if (Number.isFinite(target) && (force || Math.abs(audio.currentTime - target) > .35))
    audio.currentTime = target;
}

async function play() {
  listen.hidden = true;
  try {
    await audio.play();
  } catch (error) {
    if (error.name !== "AbortError") listen.hidden = false;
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
    if (track) audio.src = "/api/audio/" + next.queue[0];
    else {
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

// Serialize snapshots and controls so an old poll can't undo a newer action.
function update(command) {
  clearTimeout(timer);
  pending = pending.then(async () => {
    clearTimeout(timer);
    const sent = performance.now();
    try {
      const next = await request(endpoint, command);
      sampledAt = (sent + performance.now()) / 2;
      $("notice").textContent = "";
      render(next, command?.op === "seek");
    } catch (error) {
      $("notice").textContent = error.message;
      if (!command && performance.now() - sampledAt > 5000) audio.pause();
    } finally {
      timer = setTimeout(() => update(), 1000);
    }
  });
  return pending;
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
    if (audio.error) audio.load();
    align(true);
    play();
  };
  audio.onloadedmetadata = () => align(true);
  audio.onplaying = () => $("disc").classList.add("playing");
  audio.onpause = () => $("disc").classList.remove("playing");
  audio.onerror = () => {
    listen.textContent = "Retry audio";
    listen.hidden = false;
  };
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
}

start().catch(error => {
  $("session").textContent = "Disconnected";
  $("notice").textContent = error.message;
});
