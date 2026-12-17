# Slynk brand

**Name:** Slynk (always capital S, one word). **Tagline:** *Grab it. Stream it. Stay private.*

**Voice:** friendly, plain and calm. Short sentences, no jargon on the main screens. Buttons say what they do: **Add link**, **Pause**, **Delete for good**, **Watch on TV**.

## Logo

The mark is two rounded links that interlock into an abstract **S**, with a play triangle in the open space of the lower link. It is always one solid colour: violet `#7C5CFF` on light or dark, or brand ink `#1B1240` on the lilac accent. The wordmark is a heavy, rounded, forward-leaning lowercase "slynk" with a tall x-height and a plain geometric "y", in one solid colour (ink `#1B1240` on light, `#E8ECF3` on dark). In the app header it is set in Space Grotesk Bold with the same slant.

| File | Use |
|---|---|
| `brand/icon.svg` | app icon, avatar |
| `brand/icon-mono-light.svg`, `icon-mono-dark.svg` | single colour, on dark / light backgrounds |
| `brand/wordmark.svg`, `wordmark-on-light.svg` | text logo |
| `brand/logo.svg`, `logo-on-light.svg` | icon + wordmark |
| `brand/social-preview.png`, `social-preview-dark.png` | 1280×640 social card, light and dark (GitHub: Settings → Social preview) |
| `web/public/img/` | favicons (16/32/ico, violet mark, transparent), Apple touch and PWA icons (ink mark on the lilac accent) |

Regenerate everything with `make brand`. Keep clear space around the mark equal to the width of one link, and don't stretch, recolour or add effects.

## Colour

Light first, with a dark theme that follows the system (or the toggle). All tokens are in [`web/public/css/tokens.css`](../web/public/css/tokens.css), the single source of truth. No gradients: the logo and the interface use flat, solid colours.

| Token | Light | Dark | Use |
|---|---|---|---|
| Background | `#FFFFFF` | `#0B0D12` | page |
| Surface | `#F6F4FC` | `#151922` | cards (flat, no border) |
| Raised | `#EBE7F8` | `#1E2430` | secondary buttons, hover |
| Text | `#1B1240` | `#E8ECF3` | main text |
| Muted | `#5B5675` | `#8A93A6` | secondary text |
| **Accent fill** | `#BBA7FF` (hover `#A98FFF`) | same | primary buttons, with **ink text** `#1B1240` |
| Accent | `#6A4AF0` | `#7C5CFF` | focus rings, icons, progress bars |
| Protected | `#0C9A82` | `#2EE6C5` | VPN on, success |
| Warning | `#8A5200` text | `#FFB547` | low disk |
| Danger | `#D92D52` | `#FF5C7A` | destructive, "not protected" |

**Every text/background pair meets WCAG AA in both themes**; `node scripts/contrast.mjs` checks this and runs in CI.

## Type

- **Space Grotesk**: headings and the wordmark
- **Inter**: interface text
- **JetBrains Mono**: addresses and numbers

All three are self-hosted (no CDN). Licenses: `web/public/fonts/LICENSES.md`.

## Components

- Flat tinted cards with a 24&nbsp;px radius. Buttons and the segmented control are pills; the primary button is the lilac accent with dark ink text, and grows slightly on hover.
- Big, heavy, tightly tracked headings (Space Grotesk) and generous space.
- Top bar: translucent glass with a shield badge showing the VPN state.
- The VPN control is a large pill switch: teal glow when on; red with "Torrents paused" when off.
- Icons: [Lucide](https://lucide.dev) (ISC).
- Empty states are friendly, never blank.
