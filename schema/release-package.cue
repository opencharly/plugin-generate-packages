// The `release-package` command: what core passes it in the `config` of a `run` request (#RunInput of
// spec). Where the command was typed is the request's own, not the command's (D-PROTO-16).

package schema

// #ReleasePackageSubcommand — the arguments after the word `release-package`.
#ReleasePackageSubcommand: {args!: [...string]}
