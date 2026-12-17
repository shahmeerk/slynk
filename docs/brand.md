# Slynk brand

**Name:** Slynk (always capital S, one word). **Tagline:** *Grab it. Stream it. Stay private.*

**Voice:** friendly, plain and calm. Short sentences, no jargon on the main screens. Buttons say what they do: **Add link**, **Pause**, **Delete for good**, **Watch on TV**.

## Logo

The mark is two rounded links that interlock into an abstract **S**, with a teal play triangle in the open space of the lower link. The wordmark is a monoline lowercase "slynk" whose "y" tail curls into a loop.

| File | Use |
|---|---|
| `brand/icon.svg` | app icon, avatar |
| `brand/icon-mono-light.svg`, `icon-mono-dark.svg` | single colour, on dark / light backgrounds |
| `brand/wordmark.svg`, `wordmark-on-light.svg` | text logo |
| `brand/logo.svg`, `logo-on-light.svg` | icon + wordmark |
| `brand/social-preview.png` | 1280×640 social card |
| `web/public/img/` | favicons (16/32/ico), Apple touch icon, maskable PWA icons |

Regenerate everything with `make brand`. Keep clear space around the mark equal to the width of one link, and don't stretch, recolour or add effects.

## Colour

Dark first. All tokens are in [`web/public/css/tokens.css`](../web/public/css/tokens.css), the single source of truth.

| Token | Value | Use |
|---|---|---|
| Ink | `#0B0D12` | page background |
| Surface | `#151922` | cards |
| Raised | `#1E2430` | inputs, hover |
| Line | `#2A3140` | borders |
| Text | `#E8ECF3` | main text |
| Muted | `#8A93A6` | secondary text |
| Violet | `#7C5CFF` (hover `#9A80FF`) | primary actions |
| Teal | `#2EE6C5` | "protected", success |
| Warning | `#FFB547` | low disk |
| Danger | `#FF5C7A` | destructive, "not protected" |
| Gradient | 135° violet → teal | logo, accents |

A light theme uses the same hues with adjusted values. **Every text/background pair meets WCAG AA in both themes**; `node scripts/contrast.mjs` checks this and runs in CI.

## Type

- **Space Grotesk**: headings and the wordmark
- **Inter**: interface text
- **JetBrains Mono**: addresses and numbers

All three are self-hosted (no CDN). Licenses: `web/public/fonts/LICENSES.md`.

## Components

- Cards: 14&nbsp;px radius, one-pixel line border.
- Top bar: translucent glass with a shield badge showing the VPN state.
- The VPN control is a large pill switch: teal glow when on; red with "Torrents paused" when off.
- Icons: [Lucide](https://lucide.dev) (ISC).
- Empty states are friendly, never blank.
