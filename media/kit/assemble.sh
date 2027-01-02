#!/usr/bin/env bash
# Final assembly of a feature video.
# In the build folder: list.txt (ffmpeg concat list of 1920x1080 25 fps segments in order),
# vo.mp3 (voice), music.mp3, subtitles-en.srt (times on the voice's timeline).
# Writes final.mp4 (subtitles burned in), clean.mp4 and subtitles-en-fast.srt, all 10 % faster.
set -euo pipefail
SPEED=${SPEED:-1.1}
ffmpeg -v error -y -f concat -safe 0 -i list.txt -c:v libx264 -preset veryfast -crf 18 -pix_fmt yuv420p video.mp4
DUR=$(ffprobe -v error -show_entries format=duration -of csv=p=0 video.mp4)
FADE=$(python3 -c "print(max(0, $DUR - 2.7))")
ffmpeg -v error -y -i vo.mp3 -i music.mp3 -filter_complex \
  "[0:a]aresample=48000,apad=whole_dur=$DUR,asplit=2[vo][sc];[1:a]aresample=48000,volume=0.22,atrim=0:$DUR,afade=t=in:d=0.8,afade=t=out:st=$FADE:d=2.7[m];[m][sc]sidechaincompress=threshold=0.03:ratio=6:attack=20:release=400[md];[vo][md]amix=inputs=2:duration=first:normalize=0,alimiter=limit=0.95[a]" \
  -map "[a]" -c:a aac -b:a 192k audio.m4a
python3 - "$SPEED" <<'EOF'
import re, sys
F = float(sys.argv[1])
def conv(m):
    h, mi, s, ms = map(int, m.groups()); t = (h*3600 + mi*60 + s + ms/1000) / F
    return f"{int(t//3600):02d}:{int(t%3600//60):02d}:{int(t%60):02d},{int(round((t-int(t))*1000))%1000:03d}"
s = open('subtitles-en.srt').read()
open('subtitles-en-fast.srt', 'w').write(re.sub(r'(\d\d):(\d\d):(\d\d),(\d\d\d)', conv, s))
EOF
ffmpeg -v error -y -i video.mp4 -i audio.m4a -filter_complex "[0:v]setpts=PTS/$SPEED,fps=25[v];[1:a]atempo=$SPEED[a]" \
  -map "[v]" -map "[a]" -c:v libx264 -preset veryfast -crf 18 -pix_fmt yuv420p -c:a aac -b:a 192k -movflags +faststart clean.mp4
ffmpeg -v error -y -i clean.mp4 -vf "subtitles=subtitles-en-fast.srt:force_style='FontName=Inter,FontSize=15,Bold=1,PrimaryColour=&H00FFFFFF,OutlineColour=&H28151030,BackColour=&H28151030,BorderStyle=3,Outline=1.8,Shadow=0,MarginV=20'" \
  -c:v libx264 -preset veryfast -crf 19 -pix_fmt yuv420p -c:a copy -movflags +faststart final.mp4
echo "final.mp4 $(ffprobe -v error -show_entries format=duration -of csv=p=0 final.mp4)s"
