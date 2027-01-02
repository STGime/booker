# media (branch only, never merged)

Marketing video assets generated on fal.ai. Push a change to `media/jobs/current.json`
on a `media/*` branch; the `media-gen` workflow runs `media/gen.py` with the
`FAL_AI_KEY` secret and uploads the files as the `media-out` artifact.
