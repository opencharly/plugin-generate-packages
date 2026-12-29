# plugin-generate-packages

The plugin serving the `charly release-package` command: it builds charly's own
native packages for the package formats `deb`, `rpm` and `pac` (Arch Linux; `--format`
takes the nFPM names `deb`, `rpm` and `archlinux`) from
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
  [--format deb --format rpm --format archlinux]    # default: the node's format list
  [--os debian]                      # the os node/family the plugins a variant names resolve against
  [--release 2]                      # a NEW pkgrel for a republished version
  [--homepage https://example.org]
  [--signing-key key.gpg]            # deb/rpm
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
- **`--format`** lists the nFPM formats to build (`deb`, `rpm`, `archlinux`; the node's
  `format` list holds the tags `deb`, `rpm`, `pac`); without it the formats are those
  the node's `format` list declares.
- **`--os`** names the os node (or its family) the plugins a variant names resolve their
  OS packages against — the node's own name, then its family, then the words it inherits,
  the first `os_override:` key that names it standing in the place of the plugin's
  `package:` (DESIGN D-SRC-2); required when a variant names plugins.
- **Depends** of a package is core's own `depend` for the format plus the OS
  packages of the plugins the variant names (DESIGN D-CANDY-6). For a variant that
  names plugins the command resolves each named word through the call project's
  plugin closure (D-PLUG-8) to its plugin's repository and rev, reads the plugin's
  candy node from core's `node` store (D-PROTO-21), and resolves its `package:`
  list against the os node or family `--os` names: the first of the node's
  `os_override:` keys (the node's own name, its family, the words it inherits)
  standing in the place of the plugin's own `package:`. A missing plugin, candy
  or os node is an error naming it.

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
package back; `TestReleasePackageReadsTheNodeStore` runs the command through
`cmd/serve` with a host answering the `node` store, and reads the deb control and
the Arch `.PKGINFO` back; `TestTheRepositorySaysWhatThePluginDescribes` starts
`cmd/serve` through `plugintest`.

## Layout

- `charly.yml` — the plugin candy at the repository root: `module:`, `provide:`,
  `need:` and the `step:` check.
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
