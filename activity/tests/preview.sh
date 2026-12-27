set -eu
cd ..
export REFRAIN_ACTIVITY_DIR="$(mktemp -d)"
trap 'rm -rf "$REFRAIN_ACTIVITY_DIR"' EXIT
for tone in 440 880; do
  ffmpeg -loglevel error -f lavfi -i "sine=frequency=$tone:duration=24" "$REFRAIN_ACTIVITY_DIR/$tone.mp3"
done
export REFRAIN_ACTIVITY_MANIFEST="$REFRAIN_ACTIVITY_DIR/manifest.json"
cat > "$REFRAIN_ACTIVITY_MANIFEST" <<'EOF'
[{"title":"Remote example","artist":"Test","url":"https://media.example.invalid/file.mp3","durationMs":12000,"links":["https://open.spotify.com/track/example"]}]
EOF
export REFRAIN_METADATA_DIR="$REFRAIN_ACTIVITY_DIR/metadata"
mkdir "$REFRAIN_METADATA_DIR"
ffmpeg -loglevel error -f lavfi -i "sine=frequency=330:duration=24" -metadata TSRC=USABC2600001 "$REFRAIN_ACTIVITY_DIR/a.mp3"
cp "$REFRAIN_ACTIVITY_DIR/a.mp3" "$REFRAIN_ACTIVITY_DIR/b.mp3"
cat > "$REFRAIN_METADATA_DIR/Apple.xml" <<'EOF'
<plist><dict><key>Tracks</key><dict><key>7</key><dict>
<key>Name</key><string>Signal</string><key>Artist</key><string>Studio</string>
<key>Store ID</key><integer>12345678</integer><key>ISRC</key><string>USABC2600001</string>
</dict></dict></dict></plist>
EOF
cat > "$REFRAIN_METADATA_DIR/Playlist1.json" <<'EOF'
{"playlists":[{"items":[{"track":{"trackName":"Signal","artistName":"Studio","trackUri":"spotify:track:1234567890123456789012"}},{"track":{"trackName":"No recording","artistName":"Studio"}}]}]}
EOF
go run ./cmd/activity -dev
