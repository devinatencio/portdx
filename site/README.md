# portdx site

Static one-page site. No build step, no framework, no external assets.

## Preview

```sh
python3 -m http.server 8080 --directory site
# http://localhost:8080
```

## Deploy

Point Cloudflare Pages, Netlify, or GitHub Pages at this `site/` directory.
The entry point is `index.html`; the social card is `assets/og.png`.
