package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const insecurePassword = "youshallnotpass"

type Config struct {
	AllowNoVoice      bool
	Address           string
	Password          string
	BufferMs          int
	PlayoutDelay      time.Duration
	PauseFade         time.Duration
	Bitrate           int
	SearchOrder       []string
	ResumeTimeout     time.Duration
	UpdateInterval    time.Duration
	AnalysisWorkers   int
	AnalysisQueue     int
	LogLevel          string
	AudioCacheDir     string
	AudioCacheGB      int
	Normalize         bool
	NormalizeLufs     int
	StateFile         string
	DeezerARLs        []string
	DeezerLogins      []DeezerLogin
	CachePeers        []string
	CacheSecret       string
	DeezerRotation    string
	DeezerHighQuality bool
	DeezerMasterKey   string
	DeezerProxy       string
	SpotifyID         string
	SpotifySecret     string
	SpotifyProxy      string
	AppleToken        string
	AppleStorefront   string
	AppleProxy        string
	SoundCloudEnabled bool
	SoundCloudID      string
	SoundCloudProxy   string
	LocalDir          string
	HTTPHosts         []string
}

type DeezerLogin struct {
	Email    string
	Password string
}

type Lookup func(string) (string, bool)

func str(get Lookup, key, fallback string) string {
	v, ok := get(key)
	if !ok && strings.HasPrefix(key, "REFRAIN_") {
		v, ok = get("CADENCE_" + strings.TrimPrefix(key, "REFRAIN_"))
	}
	if ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func num(get Lookup, key string, fallback int) (int, error) {
	raw := str(get, key, "")
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}

func flag(get Lookup, key string, fallback bool) bool {
	switch strings.ToLower(str(get, key, "")) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}

func Load(get Lookup) (Config, error) {
	c := Config{
		AllowNoVoice:      str(get, "REFRAIN_ALLOW_NO_VOICE", "") == "true",
		Address:           str(get, "REFRAIN_ADDRESS", "0.0.0.0:2333"),
		Password:          str(get, "REFRAIN_PASSWORD", ""),
		LogLevel:          str(get, "REFRAIN_LOG_LEVEL", "info"),
		AudioCacheDir:     str(get, "REFRAIN_AUDIO_CACHE_DIR", ""),
		Normalize:         flag(get, "REFRAIN_NORMALIZE", true),
		StateFile:         str(get, "REFRAIN_STATE_FILE", ""),
		DeezerRotation:    str(get, "DEEZER_ARL_ROTATION", ""),
		DeezerHighQuality: flag(get, "DEEZER_HIGH_QUALITY", true),
		DeezerMasterKey:   str(get, "DEEZER_MASTER_KEY", ""),
		DeezerProxy:       str(get, "DEEZER_PROXY", ""),
		SpotifyID:         str(get, "SPOTIFY_CLIENT_ID", ""),
		SpotifySecret:     str(get, "SPOTIFY_CLIENT_SECRET", ""),
		SpotifyProxy:      str(get, "SPOTIFY_PROXY", ""),
		AppleToken:        str(get, "APPLE_MUSIC_TOKEN", ""),
		AppleStorefront:   str(get, "APPLE_MUSIC_STOREFRONT", "us"),
		AppleProxy:        str(get, "APPLE_MUSIC_PROXY", ""),
		SoundCloudEnabled: flag(get, "SOUNDCLOUD_ENABLED", true),
		SoundCloudID:      str(get, "SOUNDCLOUD_CLIENT_ID", ""),
		SoundCloudProxy:   str(get, "SOUNDCLOUD_PROXY", ""),
		LocalDir:          str(get, "REFRAIN_LOCAL_DIR", ""),
	}
	if c.Password == "" || c.Password == insecurePassword {
		return Config{}, errors.New("REFRAIN_PASSWORD must be set to a non-default value")
	}
	ints := []struct {
		key      string
		fallback int
		target   *int
	}{
		{"REFRAIN_BUFFER_MS", 10_000, &c.BufferMs},
		{"REFRAIN_BITRATE", 96_000, &c.Bitrate},
		{"REFRAIN_ANALYSIS_WORKERS", 2, &c.AnalysisWorkers},
		{"REFRAIN_ANALYSIS_QUEUE", 32, &c.AnalysisQueue},
		{"REFRAIN_AUDIO_CACHE_GB", 20, &c.AudioCacheGB},
		{"REFRAIN_NORMALIZE_LUFS", -14, &c.NormalizeLufs},
	}
	for _, i := range ints {
		v, err := num(get, i.key, i.fallback)
		if err != nil {
			return Config{}, err
		}
		*i.target = v
	}
	durations := []struct {
		key      string
		fallback int
		unit     time.Duration
		target   *time.Duration
	}{
		{"REFRAIN_PLAYOUT_DELAY_MS", 0, time.Millisecond, &c.PlayoutDelay},
		{"REFRAIN_PAUSE_FADE_MS", 0, time.Millisecond, &c.PauseFade},
		{"REFRAIN_RESUME_TIMEOUT_SECONDS", 300, time.Second, &c.ResumeTimeout},
		{"REFRAIN_UPDATE_INTERVAL_MS", 1000, time.Millisecond, &c.UpdateInterval},
	}
	for _, d := range durations {
		v, err := num(get, d.key, d.fallback)
		if err != nil {
			return Config{}, err
		}
		*d.target = time.Duration(v) * d.unit
	}
	c.BufferMs = max(1000, min(60_000, c.BufferMs))
	c.UpdateInterval = max(250*time.Millisecond, c.UpdateInterval)
	c.PauseFade = max(0, min(2*time.Second, c.PauseFade))
	c.AudioCacheGB = max(1, min(1000, c.AudioCacheGB))
	c.NormalizeLufs = max(-30, min(-5, c.NormalizeLufs))
	c.SearchOrder = list(get, "REFRAIN_SEARCH_ORDER", "applemusic,spotify,deezer")
	c.DeezerARLs = list(get, "DEEZER_ARL", "")
	c.DeezerLogins = parseLogins(list(get, "DEEZER_LOGIN", ""))
	c.CachePeers = list(get, "REFRAIN_CACHE_PEERS", "")
	c.CacheSecret = str(get, "REFRAIN_CACHE_SECRET", "")
	c.HTTPHosts = list(get, "REFRAIN_HTTP_HOSTS", "")
	return c, nil
}

func parseLogins(items []string) []DeezerLogin {
	var out []DeezerLogin
	for _, it := range items {
		email, pass, ok := strings.Cut(it, ":")
		if email = strings.TrimSpace(email); !ok || email == "" || pass == "" {
			continue
		}
		out = append(out, DeezerLogin{Email: email, Password: pass})
	}
	return out
}

func list(get Lookup, key, fallback string) []string {
	var out []string
	for s := range strings.SplitSeq(str(get, key, fallback), ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func FromEnv() (Config, error) {
	return Load(os.LookupEnv)
}

func (c Config) Warnings() []string {
	var out []string
	if len(c.DeezerARLs) == 0 && len(c.DeezerLogins) == 0 {
		out = append(out, "neither DEEZER_ARL nor DEEZER_LOGIN is set: search works, full-length playback does not")
	}
	if c.DeezerMasterKey == "" {
		out = append(out, "DEEZER_MASTER_KEY is not set: Deezer streams cannot be decrypted, so nothing will play")
	}
	if c.SpotifyID == "" || c.SpotifySecret == "" {
		out = append(out, "SPOTIFY_CLIENT_ID/SECRET are not set: Spotify links will not resolve")
	}
	if len(c.CachePeers) > 0 && (c.CacheSecret == "" || c.AudioCacheDir == "") {
		out = append(out, "REFRAIN_CACHE_PEERS is set but the peer cache is off: it also needs REFRAIN_CACHE_SECRET and REFRAIN_AUDIO_CACHE_DIR")
	}
	return out
}
