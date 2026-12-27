# plugin-generate-packages

The plugin serving the `charly release-package` command: it builds charly's own
native packages for the package formats `deb`, `rpm` and `pac` (Arch Linux) from
the `packaging` node of a charly.yml and the charly binary.

The packaging library lives in this repository, in `internal/packagekit`; the
plugin is its command surface: the argument definition in `schema/release-package.cue` and the run row.

## What it provides

| Word | Surface |
|---|---|
| `subcommand:release_package` | the `charly release-package` CLI — build native packages per `packaging` variant and format |

## How to use it

`charly release-package` reads the `packaging` node from a charly.yml — the single
metadata source (DESIGN D-CANDY-6, D-CANDY-11) — and builds the packages of one
variant for the requested formats.

```
charly release-package \
  --candy ./charly.yml \
  --binary ./bin/charly \
  --version 2026.225.1200 \
  --maintainer 'The Hive <packages@example.org>' \
  --license-file ./LICENSE \
  --arch amd64 \
  --out dist/ \
  [--variant full]                   # default: the variant keyed by the packaging name
  [--formats deb --formats rpm --formats archlinux]  # default: the node's format list
  [--release 2]                      # a NEW pkgrel for a republished version
  [--homepage https://example.org]
  [--signing-key key.gpg]            # deb/rpm; passphrase via NFPM_PASSPHRASE
  [--system-config charly-system.yml]  # installed at /etc/charly/charly.yml (deb, rpm, archlinux)
```

- **`--candy`** is the file whose packaging node the build reads: its `description`
  is the package description, and its `packaging` block names the formats, core's
  own depends and the variants.
- **`--maintainer`** (required) is who publishes the packages; **`--license-file`**
  (required) is the text of the license they are published under; **`--homepage`**
  is optional. The Arch package also names the maintainer as its packager.
- **`--variant`** selects an entry of `packaging.variant` (default: the one keyed by
  the packaging `name`). That variant packages as the plain name (`charly`); every
  other variant `<v>` packages as `charly-<v>`. Every variant Provides the plain
  name and Conflicts the other variants of the family.
- **`--formats`** lists the nFPM formats to build; without it the formats are those
  the node's `format` list declares.
- **`--system-config`** installs the generated system configuration at
  `/etc/charly/charly.yml` as a no-replace config file in every package it builds.
- **Depends** of a package is core's own `depend` for the format plus the OS
  packages of the plugins the variant names. Until core answers the store
  `plugin_package`, a variant that names plugins is refused by name rather than
  guessed.

## The `packaging` node

The node (spec `#Packaging`) declares the node's own `description`, and a
`packaging` block with the `name`, the `format` list, core's `depend` per package
format (`deb`/`rpm`/`pac`) and one `variant` per package of the family. A variant
names plugins by their word: `plugin` are the plugins it ships beside the binary,
`depend` the others whose packages it brings (DESIGN D-CANDY-6, D-PLUG-11):

```yaml
charly-packaging:
  description: The charly CLI and its native packages.
  packaging:
    name: charly
    format: [deb, rpm, pac]
    depend:
      deb: [ca-certificates]
      rpm: [ca-certificates]
      pac: [ca-certificates]
    variant:
      charly: {depend: [podman, doctor, clean]}
      minimal: {depend: [podman, doctor]}
```

## Development

```bash
go build ./...
go test -count=1 ./...
```

`TestGeneratePackagesE2E` drives `releasePackage` in-process and builds real deb,
rpm and Arch packages of the `testdata/charly.yml` fixture, reading the Arch
package back; `TestTheRepositorySaysWhatThePluginDescribes` starts `cmd/serve`
through `plugintest`.

## Layout

- `charly.yml` — the plugin candy at the repository root (DESIGN §4.1): `module:`,
  `provide:` and the `step:` check.
- `plugin.go` (server and meta), `cli.go` (`releasePackage`, the effect),
  `pluginpackages.go`, `schema/release-package.cue`, `cmd/serve/main.go`.
- `internal/packagekit/` — the packaging library.
- `testdata/charly.yml` — the e2e fixture.
- `.github/workflows/tag-on-merge.yml` — the CalVer tag at every merge commit.

## Related

- Owning skill: `/charly-internals:go` — the `charly release-package`
  packaging/release command reference.
- [`opencharly/spec`](https://github.com/opencharly/spec) — the `#Packaging` shape.
- [`opencharly/charly`](https://github.com/opencharly/charly) — the charly CLI and its
  `charly-packaging` node.

## License

MIT — see [LICENSE](LICENSE).
