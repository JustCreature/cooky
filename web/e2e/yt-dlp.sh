#!/bin/sh
# Stands in for yt-dlp: "downloads" the test video.
here=$(cd "$(dirname "$0")" && pwd)
while [ "$1" != "--output" ]; do shift; done
dir=$(dirname "$2")
cp "$here/reel.mp4" "$dir/video.mp4"
cp "$here/barcode.png" "$dir/video.png"
printf '{"title":"Video by chef","description":"Garlic confit toast"}' > "$dir/video.info.json"
