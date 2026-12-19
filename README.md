# plugin-generate-packages

The `charly release-package` command plugin — the single packaging engine for
the nFPM formats deb, rpm, archlinux and msix, driven by the
`packaging:` section of a charly candy's `charly.yml`.

This plugin is the **command surface only**. Every nFPM/parsing/variant/
optdepends function lives in [`sdk/packagekit`](https://github.com/opencharly/sdk)
(the shared nFPM packaging driver), which the plugin calls via
`packagekit.LoadPackaging` + `packagekit.Build`. The plugin is only the Kong
grammar + provider wiring.

## What it provides

| Capability | Surface |
|---|---|
| `subcommand:release-package` | the `charly release-package` CLI — build native packages per `packaging:` variant/format |

## How to use it

`charly release-package` reads the `packaging:` section from a charly candy's
`charly.yml` — the **single metadata source** — and builds native packages for
the requested formats from that + the CLI flags. No deps table, no PKGBUILD /
spec / debian-control, no other metadata resource.

```
charly release-package \
  --candy ./charly.yml \
  --binary ./bin/charly \
  --plugins ./plugins \
  --version 2026.225.1200 \
  --arch amd64 \
  --variant full \
  --formats deb,rpm,archlinux \
  --os ubuntu \
  --out dist/ \
  [--signing-key key.gpg]        # deb/rpm; passphrase via NFPM_PASSPHRASE
  [--msix-pfx cert.pfx]          # msix; passphrase via NFPM_MSIX_PASSPHRASE
  [--system-config charly-system.yml]  # installed at /etc/charly/charly.yml (deb, rpm, archlinux)
```

- **`--system-config` takes the generated system configuration file**, which charly's release
  step writes before the build from the compiled-in plugin set and the Box image tag. Its top-level
  `plugin:` map names the plugins every project's registry holds (DESIGN D-PLUG-4 and D-PLUG-5). The
  package installs the file verbatim at `/etc/charly/charly.yml` as a no-replace config file, so an
  upgrade leaves an administrator's edits in place. deb, rpm and archlinux carry it; the flag has
  no effect on an msix package, which has no `/etc`; a `release-package` run given no
  `--system-config` ships no such file.
- **`--candy` is the package metadata input**: the plugin reads the `packaging:`
  section from it and builds from that, the flags, and the variant plugins' own
  candies.
- **Depends** is the format's own depends plus the OS packages each variant
  plugin declares in its candy (`<plugin>.candy.yml` in the `--plugins` dir,
  shipped by the charly release). This is DESIGN D-CANDY-6, implemented by
  `sdk/packagekit` `PluginDepends`. A listed plugin with no candy fails loudly.
- **`--os`** names the target OS family (`ubuntu`, `debian`, `arch`, `fedora`, …)
  that a plugin's OS-level `distro:` sections resolve for. Without it,
  only OS-agnostic declarations apply, and a plugin declaring an OS-level section
  fails the build by name rather than having its packages dropped.
- **`--variant`** selects an entry of `packaging.variant` (default: the one keyed by
  the packaging `name`). That variant packages as the plain name (`charly`); every
  other variant `<v>` packages as `charly-<v>`. The `--plugins` dir is filtered to
  the variant's `plugin` list; a plugin in its `depend` list contributes its
  packages to `Depends` without being shipped.
- **One `--arch` per invocation** — `--binary`/`--plugins` are arch-specific, so a
  distro workflow loops over `amd64`/`arm64`.
- A variant naming a plugin absent from `--plugins` fails loudly.

## The `packaging:` section

The `packaging:` section (spec `#Packaging`, DESIGN D-CANDY-6) declares the package
metadata, what core itself needs per package format (`depend`, keyed `deb`/`rpm`/
`pac`), one `variant` per package of the family, and per-format metadata that
is not a dependency (`formats`, keyed by the nFPM format names):

```yaml
packaging:
  name: charly
  description: the charly CLI
  maintainer: OpenCharly <maintainers@opencharly.ai>
  homepage: https://opencharly.ai
  license: MIT
  depend:
    deb: [podman]
    pac: [podman]
  variant:
    charly:
      description: the default plugin set
      plugin: [plugin-a, plugin-b]
    minimal:
      description: the minimal plugin set
      plugin: [plugin-a]
  formats:
    archlinux:
      optdepends:
        libvirt: for VM management
```

## Development

```bash
go test ./...   # CLI parse tests + the e2e (builds a package per format + per variant)
```

The e2e drives the full plugin path (`runFromArgs` → Kong parse →
`runGeneratePackages` → `sdk/packagekit.Build`) against the `testdata/charly.yml`
fixture and asserts the packages land with the right structure.

## Release

On a `v*` tag push, the release workflow publishes the prebuilt
`generate-packages-linux-<arch>` binaries (amd64 + arm64, `CGO_ENABLED=0`) + the
committed `generate-packages.providers` manifest (content:
`subcommand:release-package`) as release assets. The per-distro package repos
download the amd64 asset and drop it into `/usr/lib/charly/plugins/` so
`charly release-package` resolves project-less via `discoverBakedPluginWords`.

## Layout

- `charly.yml` — the plugin candy at the repository root (DESIGN §4.1): `module:`, `provide:` and
  the `step:` check.
- `plugin.go` (server + meta), `runrow.go` (the `run` row),
  `cli.go` (the Kong grammar + effect), `schema/release-package.cue`,
  `testdata/charly.yml`, `cmd/serve/main.go`.
- `generate-packages.providers` — the committed providers manifest
  (`subcommand:release-package`).
- `.github/workflows/release.yml` — the release asset publish.
- `.github/workflows/tag-on-merge.yml` — the CalVer tag at every merge commit.

## Related

- Owning skill: `/charly-internals:go` — the `charly release-package`
  packaging/release command reference (the plugin's user-facing surface). This
  candy carries no `skill:` entity of its own; the command is documented by the
  existing `/charly-internals:go` page, so this is a record, not a gap.
- [`opencharly/sdk`](https://github.com/opencharly/sdk) — `packagekit`.
- [`opencharly/charly`](https://github.com/opencharly/charly) — the charly CLI.

## License

MIT — see [LICENSE](LICENSE).
