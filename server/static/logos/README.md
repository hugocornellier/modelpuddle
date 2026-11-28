# Model family logos

The badges before model names (see `server/model_families.json` and `server/model_badges.go`).
Every logo is a trademark of its owner, used only to show which maker a model comes from; the
site implies no endorsement (see the Logos note on /about). The files are shown as published:
never recoloured or redrawn.

## LobeHub icons (MIT)

From `@lobehub/icons-static-svg` version 1.102.0 (published 2026-11-02), fetched from
`https://unpkg.com/@lobehub/icons-static-svg@1.102.0/icons/<file>`. Each file's sha256 matched
the integrity in unpkg's `?meta` listing for that version, and each holds only `svg`, `title`,
`path`, `g`, `defs`, `linearGradient`, `stop`, `clipPath` and `mask` elements: no scripts, no
links, no external references. The package's package.json gives its licence as MIT (author
LobeHub, source https://github.com/lobehub/lobe-icons); the package itself ships no LICENSE
file. The MIT licence covers LobeHub's drawings; the marks remain their owners' trademarks.

| File | Maker |
| --- | --- |
| qwen-color.svg | Qwen (Alibaba) |
| gemma-color.svg | Gemma (Google) |
| meta-color.svg | Meta (Llama, Muse) |
| mistral-color.svg | Mistral AI |
| nvidia-color.svg | NVIDIA (Nemotron) |
| ibm.svg | IBM (Granite) |
| microsoft-color.svg | Microsoft (Phi) |
| openai.svg | OpenAI (gpt-oss) |
| zai.svg | Z.ai, formerly Zhipu (GLM) |
| xiaomimimo.svg | Xiaomi MiMo |
| liquid.svg | Liquid AI (LFM) |
| deepseek-color.svg | DeepSeek |
| cohere-color.svg | Cohere (North) |
| poolside-color.svg | Poolside (Laguna) |

The one-colour files (ibm, openai, zai, xiaomimimo, liquid) draw in `currentColor`, which is
black in an `<img>`, on the badge's light disc. The Gemma mark's pale blue gradient fades on the
light disc, so it sits on the dark one.

## Hugging Face organisation avatars

LobeHub has no icon for these makers, so the badge uses the avatar each maker set on its own
Hugging Face organisation, converted from WebP to PNG and scaled to 128 px (sips), nothing
else changed. These are not MIT licensed: they are the makers' own marks.

| File | Maker | Source |
| --- | --- | --- |
| ornith.png | Ornith AI (ornith on Ollama links its release post at deep-reinforce.com) | https://huggingface.co/ornith-ai, avatar https://cdn-avatars.huggingface.co/v1/production/uploads/68661bce022667cf9c7534fb/dwzGCqj9B7NGaJRO-NjjP.png (the same bird mark as the logo on deep-reinforce.com) |
| prism-ml.png | Prism ML (bonsai) | https://huggingface.co/prism-ml, avatar https://cdn-avatars.huggingface.co/v1/production/uploads/6920b71747acb07530915d41/mEaEo0tgAYZn-NB6S-nuP.png |
| recursive.png | Recursive Superintelligence (flint) | https://huggingface.co/RecursiveSI, avatar https://cdn-avatars.huggingface.co/v1/production/uploads/6a7166893cf1b834b1a7dfff/B8aWcllku8aYdub8_vi2A.png (a white mark, so it sits on a dark disc) |

## Monograms

Thinking Machines Lab (inkling) has only a wordmark, so its badge is the letter T. Any model
`model_families.json` does not list gets the first letter of its tag.
