---
title: Contribute and build this site
weight: 100
---
# Contribute

Use the [issue tracker](https://github.com/arran4/gocdm/issues) for bugs and proposals,
and [pull requests](https://github.com/arran4/gocdm/pulls) for review. Architectural
work and release blockers are tracked there. Keep user guidance here; development
history and implementation reasoning belong in issues and PR descriptions.

For Go APIs and native embedding, see [pkg.go.dev](https://pkg.go.dev/github.com/arran4/gocdm)
and the [C embedding example](https://github.com/arran4/gocdm/tree/master/examples/embedding/c).
Run normal PAM and nopam tests and race detection when changing application code.
Real filesystem/OS tests must use isolated temporary environments; use embedded
`testdata` fixtures for multiline Go test input.

## Preview the website

Use **Hugo extended 0.171.0**, the version pinned by the documentation workflow:

```sh
git submodule update --init --recursive
hugo server --source docs
hugo --source docs --minify --panicOnWarning
python3 scripts/check-docs-links.py docs/public
```

The Book theme is pinned as a submodule. The site uses the `/gocdm/` project path.
Generated HTML and resources are ignored. Relevant pull requests build and validate
the site without publishing it; master deploys through the official GitHub Pages
environment. Publishing documentation does not tag or release the application.
