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
go run ./cmd/activity -dev
