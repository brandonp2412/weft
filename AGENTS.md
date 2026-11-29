# Wrapping up work

- Whenever you finish a bug/feature, `make` and restart any instances of weft
with the newly built binary.
- Before restarting Weft, check the running process's terminal and color
  environment. Codex's shell on Glass can export `NO_COLOR=1`, which Foot
  passes to Weft and disables colors. For a normal color-enabled launch, start
  Foot with `env -u NO_COLOR /usr/bin/foot /home/brandon/.local/bin/weft`.
  Preserve any intentional color overrides from the original session and
  verify the new Weft process has the expected `TERM`, `COLORTERM`, and
  `NO_COLOR` values.
- Before handing back changes, format the Go files you changed with `gofmt -w`
(or use `make fmt` for the whole tree), then run `make check`. It checks formatting,
runs `go vet`, and runs the Go tests with the race detector. Fix failures caused
by your changes and report any remaining failures.
- Once everything looks good, git commit
