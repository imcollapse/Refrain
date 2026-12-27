package activity

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

type Auth struct {
	AppID string
	Key   ed25519.PublicKey
	Local bool
}

type identity struct {
	App     string `json:"application_id"`
	User    string `json:"user_id"`
	Channel string `json:"channel_id"`
	Created int64  `json:"created_at"`
	Expires int64  `json:"expires_at"`
}

// Discord signs the decoded proxy payload, not the request body.
func (a Auth) channel(r *http.Request) string {
	if a.Local {
		return "local"
	}
	b, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Discord-Proxy-Payload"))
	if err != nil || len(b) > 4096 {
		return ""
	}
	sig, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Signature-Ed25519"))
	if err != nil || len(a.Key) != ed25519.PublicKeySize || !ed25519.Verify(a.Key, b, sig) {
		return ""
	}
	var id identity
	now := time.Now().Unix()
	if json.Unmarshal(b, &id) != nil || id.App == "" || id.App != a.AppID || id.User == "" ||
		id.Created > now+30 || id.Expires <= now || strconv.FormatInt(id.Created, 10) != r.Header.Get("X-Signature-Timestamp") {
		return ""
	}
	r.SetPathValue("expires", strconv.FormatInt(id.Expires, 10))
	return id.Channel
}
