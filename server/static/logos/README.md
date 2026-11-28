# Model family logos

The badges before model names (see `server/model_families.json` and `server/model_badges.go`).
Every logo is a trademark of its owner, used only to show which maker a model comes from; the
site implies no endorsement (see the Logos note on /about). Each is the maker's own square mark,
chosen to read at 12 px on a board and at 36 px in the 60 px badge of a model profile; wordmarks are avoided, since
they cannot be read that small. Unless a section below says what was changed, the files are as
published: never recoloured or redrawn.

`model_families.json` sets how each sits in its disc: `dark` puts a light logo on the dark disc,
`fill` lets a logo with its own background fill the disc, and `scale` (a percentage, with a
matching `.zNN` rule in style.css) evens out visual weight. The square marks (Microsoft, NVIDIA,
Z.ai, Xiaomi) are at 90 so their corners clear the ring on the 20 px badge; Recursive's PNG has a
wide transparent margin, so it is at 125.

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
| meta-color.svg | Meta (Llama, Muse) |
| mistral-color.svg | Mistral AI |
| nvidia-color.svg | NVIDIA (Nemotron) |
| microsoft-color.svg | Microsoft (Phi) |
| openai.svg | OpenAI (gpt-oss) |
| zai.svg | Z.ai, formerly Zhipu (GLM) |
| liquid.svg | Liquid AI (LFM) |
| deepseek-color.svg | DeepSeek |
| cohere-color.svg | Cohere (North) |
| poolside-color.svg | Poolside (Laguna) |

The one-colour files (openai, zai, liquid) draw in `currentColor`, which is black in an `<img>`,
on the badge's light disc.

## Made from the makers' own files

These three are built from official artwork; each changed step is listed.

| File | Maker | Source and what was changed |
| --- | --- | --- |
| gemma.svg | Gemma (Google) | Google DeepMind's Gemma icon, `https://storage.googleapis.com/gdm-deepmind-com-prod-public/media/original_images/nav__dm__gemma__large.svg` (the icon deepmind.google/models/gemma shows for Gemma), fetched 2026-11-28, sha256 `6e8124788ad93b54be99e45d261c7ceb686f4f4f5434403b73cdc706f6c0362e`. That file draws the Gemma sparkle as a thin outline, which is a faint hairline at badge size. The outline's inside was filled: the sparkle was rendered at 2048 px, the area its outline encloses filled, and that solid shape traced back to a vector (potrace 1.16); it matches the outline's outer edge. Its fill is the file's own gradient, unchanged (#3186FF, #346BF1 at 49.754%, #4FA0FF, along the same axis, bottom left to top right), and the view box is cropped to the sparkle. Shape and colours are Google's; the only change is solid instead of outlined. LobeHub's gemma-color.svg (the Gemma construction lines around a small sparkle) was used before; it is mostly hairlines and read as a faint outline at 12 px. |
| ibm-granite.svg | IBM Granite | The avatar of IBM's Granite organisation on Hugging Face and GitHub (https://huggingface.co/ibm-granite, avatar `https://cdn-avatars.huggingface.co/v1/production/uploads/639bcaa2445b133a4e942436/CEW-OjXkRkDNmTxSu8Egh.png`; https://github.com/ibm-granite) is IBM's 8-bar logo in white on IBM blue; Granite has no symbol of its own (none on ibm.com/granite either). That avatar is a 200 px lossy WebP, so the file draws the same thing in vector: LobeHub's ibm.svg 8-bar path (MIT, the version above) in white at 80% on a square of #0F62FE (IBM Blue 60, the avatar's colour). It fills the disc. |
| xiaomi.svg | Xiaomi (MiMo) | Xiaomi's logo, from the inline SVG in the header of https://www.mi.com/global/ (fetched 2026-11-28): its #FF6900 squircle and its white "mi" letters, moved 111.75 units left so they sit centred on the squircle, exactly as in Xiaomi's own favicon (`https://i02.appmifile.com/i18n/scm/favicon.png`, checked by overlay). The MiMo team's own avatars (Hugging Face and GitHub XiaomiMiMo) and LobeHub's xiaomimimo.svg are the "Xiaomi MiMo" wordmark, which cannot be read at badge size. |

## Hugging Face organisation avatars

LobeHub has no icon for these makers, so the badge uses the avatar each maker set on its own
Hugging Face organisation, converted from WebP to PNG and scaled to 128 px (sips), nothing
else changed. These are not MIT licensed: they are the makers' own marks.

| File | Maker | Source |
| --- | --- | --- |
| ornith.png | Ornith AI (ornith on Ollama links its release post at deep-reinforce.com) | https://huggingface.co/ornith-ai, avatar https://cdn-avatars.huggingface.co/v1/production/uploads/68661bce022667cf9c7534fb/dwzGCqj9B7NGaJRO-NjjP.png (the same bird mark as the logo on deep-reinforce.com); it fills the disc |
| prism-ml.png | Prism ML (bonsai) | https://huggingface.co/prism-ml, avatar https://cdn-avatars.huggingface.co/v1/production/uploads/6920b71747acb07530915d41/mEaEo0tgAYZn-NB6S-nuP.png |
| recursive.png | Recursive Superintelligence (flint) | https://huggingface.co/RecursiveSI, avatar https://cdn-avatars.huggingface.co/v1/production/uploads/6a7166893cf1b834b1a7dfff/B8aWcllku8aYdub8_vi2A.png (a white mark, so it sits on a dark disc) |

## Monograms

Thinking Machines Lab (inkling) has only a wordmark: its Hugging Face (thinkingmachines) and
GitHub (thinking-machines-lab) avatars are the words "THINKING MACHINES", and thinkingmachines.ai's
favicon is a plain dark square. So its badge is the letter T. Any model `model_families.json`
does not list gets the first letter of its tag.
