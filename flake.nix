{
  # A devShell and nothing else. `nix develop` (or direnv's `use flake`) prepends its PATH, so an
  # editor terminal compiles with the same Go as `make check`.
  #
  # Linters and other Go tools are deliberately absent: the Makefile pins each one and fetches it
  # with `go run pkg@version`, never from PATH. A copy here would be a second, differently pinned
  # version of a gate's own tool, which is exactly what broke `make lint` on go1.27.3.
  description = "Tezos Delegation Service";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    flake-parts = {
      url = "github:hercules-ci/flake-parts";
      inputs.nixpkgs-lib.follows = "nixpkgs";
    };
  };

  outputs =
    inputs@{ flake-parts, ... }:
    flake-parts.lib.mkFlake { inherit inputs; } {
      # Where this is developed (an aarch64 Linux sandbox and an Apple-silicon Mac) plus x86_64
      # Linux, which covers WSL and most reviewers' and CI machines: the project is meant to be
      # run by people other than its author. Intel Macs are left out. Not a default-systems
      # sweep: every extra entry is eval work for a platform nobody builds on.
      systems = [
        "aarch64-linux"
        "aarch64-darwin"
        "x86_64-linux"
      ];

      perSystem =
        { pkgs, ... }:
        {
          devShells.default = pkgs.mkShell {
            packages = [
              # 1.27.4: earlier 1.27 patches miscount coverage (golang/go#80974) or carry a net/http
              # server crash (GO-2026-6859). flake.lock's nixpkgs decides the exact patch; it can lag
              # the Dockerfiles and CI (they build what ships): see CONTRIBUTING.md.
              pkgs.go_1_27
              pkgs.gopls
              pkgs.gotools
              # The devcontainer adds SYS_PTRACE for it.
              pkgs.delve
              pkgs.pre-commit
              pkgs.gnumake
              # xdg-open, which `make coverage-svg` tries first on Linux.
              pkgs.xdg-utils
            ];

            # Nix's compiler wrapper adds _FORTIFY_SOURCE and friends, which warn or fail for cgo
            # code built without optimisation, as delve and -race builds do.
            hardeningDisable = [ "all" ];

            # Register the git hook on shell entry so nobody has to remember `make hooks`, and
            # re-register it once it goes stale: pre-commit writes absolute nix-store paths into the
            # hook (its bash and its python), and after a flake update plus a garbage collection
            # they vanish, failing every commit with "cannot exec .git/hooks/pre-commit". Guarded
            # and quiet: entering the shell must not fail because of it.
            shellHook = ''
              hook=.git/hooks/pre-commit
              if [ -d .git ]; then
                shell=$(head -n1 "$hook" 2>/dev/null | sed -n 's/^#!//p' | cut -d' ' -f1)
                python=$(sed -n 's/^INSTALL_PYTHON=//p' "$hook" 2>/dev/null)
                if [ ! -x "$shell" ] || [ ! -x "$python" ]; then
                  pre-commit install --overwrite >/dev/null 2>&1 || true
                fi
              fi
            '';
          };
        };
    };
}
