# Feature video settings

Settings for short explainer videos about product features. They come from the first video
("Kindergeburtstag in fünf Buchungen", January 2027), which was approved as a template.

## Format

- 16:9, 1920 × 1080, 25 fps, H.264 (CRF 18–19), AAC 192 kbps. Length 60–75 s before the speed-up.
- German voice-over, English subtitles. Two deliverables: subtitles burned in, and a clean version plus an `.srt` file.
- Finally the whole video is sped up 10 % (`setpts=PTS/1.1`, `atempo=1.1`, subtitle times ÷ 1.1). 70 s became 64 s.
- 9:16 cut for social media is optional, after the 16:9 version is approved.

## Story structure

About 10 scenes, around 135 spoken words before the speed-up:
1–6: the problem, told with an invented character (story scenes, no real venue or brand).
7: colour wipe to brand purple + logo.
8–9: the solution on real product screens (widget / admin), never AI-generated screens.
10: end card: logo, "Jetzt kostenlos testen", tobelo.app.

Narrator: male, third person ("ein Vater"), calm and warm.

## Voice

- `fal-ai/elevenlabs/tts/eleven-v3`, voice `Daniel`, `language_code: "de"`, `stability: 0.5`, `timestamps: true`.
- Write "tobelo punkt app" in the script for the URL.
- The response's `timestamps` (character times) give sentence and word times for cuts and subtitles.

## Picture style

- Image model: `fal-ai/nano-banana-2` (first frame), `fal-ai/nano-banana-2/edit` with `image_urls: [style reference]` for all further stills, `aspect_ratio 16:9`, `resolution 1K` ($0.08 per image).
- Style reference: `assets/style-reference.png` (upload it again; fal URLs may expire).
- Style prompt (append to every still):
  > Keep exactly the same flat 2D illustration style, colour palette (cream, peach, warm orange, deep navy, purple #5B3DF5 accent), paper grain and character design as the reference image. The father must look identical: short brown hair, light stubble, mustard-yellow sweater. No logos, no brand names, no readable text unless stated. Wide 16:9.
- Staff character: young woman, dark hair in a ponytail, plain purple polo shirt without text. Say "exactly ONE person, no customers" when only one person should be in the picture.
- First-frame prompt (kitchen scene) is in `examples/kindergeburtstag/job-round-1.json`.

## Animation

- Only scenes with people moving are AI-animated (about 3–4 per video). Screens, cards, logo and product scenes are animated locally (free).
- `fal-ai/kling-video/v3/standard/image-to-video`, `generate_audio: false`, `duration` 5–7 s, $0.084 per second without sound.
- Prompt starts with "Flat 2D animated explainer style." and ends with "Keep the exact flat 2D illustration style and colours; no new objects, no new people, no text, no camera cuts."
- Negative prompt: `3D, photorealistic, morphing, distorted face, extra fingers, extra people, text distortion, flicker, blur, camera cut`.
- Clips come at 1284 × 716: `scale=-2:1080:flags=lanczos,crop=1920:1080,fps=25`.

## Local scenes

- One HTML page per video (`examples/kindergeburtstag/local.html` as the template) with `window.render(t)` on the voice-over's timeline; every element is positioned from `t`, no CSS animation.
- Render with `render-frames.mjs` (Playwright, JPEG q92), encode with ffmpeg.
- Product screens: shoot the real widget and admin from a local API (`STORE=memory SEED_FIXTURE=1 SIMULATE_PAYMENTS=1`) with Playwright at 2× scale; zoom the camera to the highlighted part (about 1.55×) and keep the bottom 155 px free for subtitles.
- Highlight ring: 6 px `#5b3df5`, radius 16 px. Logo mark on purple: `assets/mark-light.svg`.
- Fonts: Inter.

## Music

- `fal-ai/elevenlabs/music`, `force_instrumental: true`, `music_length_ms` = video length + 2 s ($0.60 per started minute).
- Prompt: warm plucked acoustic guitar, light piano, brushed percussion, ~100 bpm, calm and slightly pensive for the problem part, brighter and hopeful from the logo scene on, clean ending.
- Mix: music `volume=0.22`, ducked under the voice (`sidechaincompress=threshold=0.03:ratio=6:attack=20:release=400`), fade in 0.8 s, fade out 2.7 s, `alimiter=limit=0.95`.

## Subtitles

- One cue per German sentence; sentences with a colon split into two cues at the colon.
- At most 2 lines, 42 characters a line, split at a comma where possible.
- Burn-in style: `FontName=Inter,FontSize=15,Bold=1,PrimaryColour=&H00FFFFFF,OutlineColour=&H28151030,BackColour=&H28151030,BorderStyle=3,Outline=1.8,Shadow=0,MarginV=20`.

## Generation and budget

- fal runs through GitHub Actions on a `media/*` branch (`media-gen` workflow, secret `FAL_AI_KEY`); put jobs in `media/jobs/current.json`, push, download the `media-out` artifact with `gh run download`.
- Budget cap for the first video: €30. Actual spend: about $4.30 (voice ≈ $0.10, 12 stills ≈ $1, 4 clips ≈ $2, music $1.20).
- Order: script + storyboard (approved) → voice samples + one style frame (approved) → full voice + stills → one test clip → remaining clips → local scenes → music → assembly.
