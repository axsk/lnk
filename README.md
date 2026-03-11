# lnk

A small CLI for managing symlinks declaratively. Useful when working with distributed filesystems with quotas (home, scratch, data) where you want to keep large directories on a different filesystem but access them from a consistent path.

## Install

```bash
git clone https://github.com/yourname/lnk
cd lnk
go build -o lnk .
```

Or with pixi:

```bash
pixi run build
```

Put the resulting `lnk` binary somewhere on your `$PATH`.

## Config

Links are stored in `~/.config/lnk/symlinks.conf`, one per line:

```
~/.julia/artifacts       -> /scratch/$USER/julia/artifacts
~/.cache                 -> /scratch/$USER/cache
~/projects/*/checkpoints -> /scratch/$USER/projects/*/checkpoints
```

- `~` and `$ENV_VARS` are expanded at runtime, not stored expanded
- Lines starting with `#` are comments
- Glob patterns (`*`) in the source are matched against existing directories and mapped to the corresponding target structure

## Usage

```
lnk check                        report status of all links
lnk apply                        create or fix all links
lnk apply --dry-run              preview changes without applying
lnk apply --migrate              move real dirs to target, then link
lnk apply --migrate --force-target  overwrite target if it already has data
lnk add <src> <target>           add an entry to config
lnk remove <src>                 remove an entry from config
lnk remove <src> --delete        also remove the symlink from disk
```

## Status output

```
ok          ~/.cache -> /scratch/user/cache
missing     ~/.julia/artifacts
stale       ~/.cache (points to /old/path)
conflict    ~/.config/nvim (real path) [target has data]
```

## Migration

When a real directory already exists at the source path, `--migrate` will copy its contents to the target and replace it with a symlink:

```bash
lnk apply --migrate
```

If the target already has data, `lnk` will refuse unless `--force-target` is also passed, which clears the target before copying.

## Glob rules

Glob entries match existing source directories and create corresponding target directories automatically:

```
~/projects/*/checkpoints -> /scratch/$USER/projects/*/checkpoints
```

Given `~/projects/foo/checkpoints` and `~/projects/bar/checkpoints` exist, this creates:

```
~/projects/foo/checkpoints -> /scratch/user/projects/foo/checkpoints
~/projects/bar/checkpoints -> /scratch/user/projects/bar/checkpoints
```

New project directories are picked up automatically on the next `lnk apply`.

