#!/bin/sh
# Regenerate the README screenshots, GIFs and the demo video.
# Needs: vault, vhs (brew install vhs), ffmpeg. Run from the repo root:
#   docs/demo/record.sh
# Everything runs against a throwaway `vault server -dev` with fake data.
set -e
cd "$(dirname "$0")/../.."
go build -ldflags "-X main.version=$(git describe --tags --abbrev=0 | sed s/^v//)" -o vault-tui .
mkdir -p docs/demo/out
for tape in tui approle cli intro; do
  pkill -f "dev-listen-address=127.0.0.1:18300" 2>/dev/null || true
  sleep 1
  rm -rf .demo-home
  vault server -dev -dev-root-token-id=root -dev-listen-address=127.0.0.1:18300 >/dev/null 2>&1 &
  docs/demo/seed.sh >/dev/null
  vhs "docs/demo/$tape.tape"
done
pkill -f "dev-listen-address=127.0.0.1:18300" 2>/dev/null || true
rm -rf .demo-home
cp docs/demo/out/tui.gif docs/demo/out/approle.gif docs/demo/out/cli.gif docs/images/
cp docs/demo/out/secret.png docs/demo/out/picker.png docs/demo/out/versions.png \
   docs/demo/out/editor.png docs/demo/out/policy.png docs/images/
cp docs/demo/out/approle.png docs/images/approle-manager.png
cd docs/demo/out
printf "file 'intro.mp4'\nfile 'tui.mp4'\nfile 'approle.mp4'\nfile 'cli.mp4'\n" > list.txt
ffmpeg -v error -y -f concat -safe 0 -i list.txt -c:v libx264 -pix_fmt yuv420p -crf 20 -movflags +faststart vault-tui-demo.mp4
echo "done: docs/images/*, docs/demo/out/vault-tui-demo.mp4"
