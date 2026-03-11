package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

var configFile = filepath.Join(os.Getenv("HOME"), ".config", "lnk", "symlinks.conf")

func expand(p string) string {
	p = os.ExpandEnv(p)
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, p[2:])
	}
	return p
}

type Entry struct {
	Src, Tgt string
	IsGlob   bool
}

func readEntries() []Entry {
	f, err := os.Open(configFile)
	if err != nil {
		return nil
	}
	defer f.Close()

	var entries []Entry
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "->", 2)
		if len(parts) != 2 {
			continue
		}
		src := strings.TrimSpace(parts[0])
		tgt := strings.TrimSpace(parts[1])
		entries = append(entries, Entry{
			Src:    src,
			Tgt:    tgt,
			IsGlob: strings.Contains(src, "*"),
		})
	}
	return entries
}

func expandGlob(e Entry) [][2]string {
	src := expand(e.Src)
	tgt := expand(e.Tgt)

	matches, err := filepath.Glob(src)
	if err != nil || len(matches) == 0 {
		return nil
	}

	srcParts := strings.SplitN(e.Src, "*", 2)
	srcBase := expand(strings.TrimRight(srcParts[0], "/"))

	tgtParts := strings.SplitN(tgt, "*", 2)
	tgtBase := strings.TrimRight(tgtParts[0], "/")
	tgtSuffix := ""
	if len(tgtParts) > 1 {
		tgtSuffix = tgtParts[1]
	}

	var pairs [][2]string
	for _, match := range matches {
		rel, err := filepath.Rel(srcBase, match)
		if err != nil {
			continue
		}
		captured := rel
		if tgtSuffix != "" {
			captured = strings.TrimSuffix(rel, tgtSuffix)
			captured = strings.Trim(captured, "/")
		}
		concreteTgt := filepath.Join(tgtBase, captured+tgtSuffix)
		pairs = append(pairs, [2]string{match, concreteTgt})
	}
	return pairs
}

type linkStatus int

const (
	statusOK       linkStatus = iota
	statusMissing             // src doesn't exist
	statusStale               // src is symlink pointing elsewhere
	statusConflict            // src exists but is not a symlink
)

type tgtStatus int

const (
	tgtMissing tgtStatus = iota // target doesn't exist
	tgtEmpty                    // target exists, is empty dir
	tgtHasData                  // target exists, has content
)

func checkLink(src, tgt string) (linkStatus, string) {
	cur, err := os.Readlink(src)
	if err == nil {
		if cur == tgt {
			return statusOK, cur
		}
		return statusStale, cur
	}
	if _, err := os.Lstat(src); err == nil {
		return statusConflict, ""
	}
	return statusMissing, ""
}

func checkTarget(tgt string) tgtStatus {
	entries, err := os.ReadDir(tgt)
	if err != nil {
		return tgtMissing
	}
	if len(entries) == 0 {
		return tgtEmpty
	}
	return tgtHasData
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		dstPath := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(dstPath, info.Mode())
		}
		return copyFile(path, dstPath, info.Mode())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func applyLink(src, tgt string, migrate, forceTgt, dry bool) {
	status, cur := checkLink(src, tgt)

	switch status {
	case statusOK:
		fmt.Println("ok        ", src)
		return

	case statusStale:
		fmt.Println("repoint   ", src, "(was ->", cur+")")
		if !dry {
			os.Remove(src)
		}

	case statusConflict:
		if !migrate {
			fmt.Println("conflict  ", src, "(real path, use --migrate)")
			return
		}
		ts := checkTarget(tgt)
		switch ts {
		case tgtHasData:
			if !forceTgt {
				fmt.Println("conflict  ", tgt, "(target has data, use --force-target to overwrite)")
				return
			}
			fmt.Println("overwrite ", tgt, "(--force-target)")
			if !dry {
				if err := os.RemoveAll(tgt); err != nil {
					fmt.Fprintln(os.Stderr, "  error clearing target:", err)
					return
				}
			}
		case tgtEmpty:
			fmt.Println("migrate   ", src, "-> (empty target)", tgt)
		case tgtMissing:
			fmt.Println("migrate   ", src, "->", tgt)
		}
		if !dry {
			if err := os.MkdirAll(filepath.Dir(tgt), 0755); err != nil {
				fmt.Fprintln(os.Stderr, "  error creating target dir:", err)
				return
			}
			if err := copyDir(src, tgt); err != nil {
				fmt.Fprintln(os.Stderr, "  error copying:", err)
				return
			}
			bak := src + ".bak"
			if err := os.Rename(src, bak); err != nil {
				fmt.Fprintln(os.Stderr, "  error renaming to .bak:", err)
				return
			}
			if err := os.RemoveAll(bak); err != nil {
				fmt.Fprintln(os.Stderr, "  error removing .bak:", err)
				return
			}
		}

	case statusMissing:
		// fall through to create
	}

	fmt.Println("create    ", src, "->", tgt)
	if !dry {
		os.MkdirAll(filepath.Dir(src), 0755)
		if err := os.Symlink(tgt, src); err != nil {
			fmt.Fprintln(os.Stderr, "  error:", err)
		}
	}
}

func printStatus(src, tgt string) {
	status, cur := checkLink(src, tgt)
	ts := checkTarget(tgt)

	tgtNote := ""
	switch ts {
	case tgtHasData:
		tgtNote = " [target has data]"
	case tgtEmpty:
		tgtNote = " [target empty]"
	}

	switch status {
	case statusOK:
		fmt.Println("ok        ", src, "->", tgt)
	case statusStale:
		fmt.Println("stale     ", src, "(points to", cur+")"+tgtNote)
	case statusConflict:
		fmt.Println("conflict  ", src, "(real path)"+tgtNote)
	case statusMissing:
		fmt.Println("missing   ", src+tgtNote)
	}
}

func main() {
	root := &cobra.Command{Use: "lnk"}

	root.AddCommand(
		&cobra.Command{
			Use:   "check",
			Short: "Report status of all symlinks",
			Run: func(cmd *cobra.Command, args []string) {
				for _, e := range readEntries() {
					if e.IsGlob {
						pairs := expandGlob(e)
						if len(pairs) == 0 {
							fmt.Println("no matches", e.Src)
							continue
						}
						for _, p := range pairs {
							printStatus(p[0], p[1])
						}
					} else {
						printStatus(expand(e.Src), expand(e.Tgt))
					}
				}
			},
		},

		func() *cobra.Command {
			cmd := &cobra.Command{
				Use:   "apply",
				Short: "Create or fix all symlinks",
				Run: func(cmd *cobra.Command, args []string) {
					dry, _ := cmd.Flags().GetBool("dry-run")
					migrate, _ := cmd.Flags().GetBool("migrate")
					forceTgt, _ := cmd.Flags().GetBool("force-target")
					for _, e := range readEntries() {
						if e.IsGlob {
							pairs := expandGlob(e)
							if len(pairs) == 0 {
								fmt.Println("no matches", e.Src)
								continue
							}
							for _, p := range pairs {
								if !dry {
									os.MkdirAll(p[1], 0755)
								}
								applyLink(p[0], p[1], migrate, forceTgt, dry)
							}
						} else {
							applyLink(expand(e.Src), expand(e.Tgt), migrate, forceTgt, dry)
						}
					}
				},
			}
			cmd.Flags().Bool("dry-run", false, "preview changes")
			cmd.Flags().Bool("migrate", false, "copy real dirs/files to target, then link")
			cmd.Flags().Bool("force-target", false, "overwrite target if it already has data (requires --migrate)")
			return cmd
		}(),

		&cobra.Command{
			Use:   "add [src] [target]",
			Short: "Add a symlink entry to config",
			Args:  cobra.ExactArgs(2),
			Run: func(cmd *cobra.Command, args []string) {
				os.MkdirAll(filepath.Dir(configFile), 0755)
				f, _ := os.OpenFile(configFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
				defer f.Close()
				fmt.Fprintf(f, "%s -> %s\n", args[0], args[1])
				fmt.Println("added", args[0], "->", args[1])
			},
		},

		func() *cobra.Command {
			cmd := &cobra.Command{
				Use:   "remove [src]",
				Short: "Remove a symlink entry from config",
				Args:  cobra.ExactArgs(1),
				Run: func(cmd *cobra.Command, args []string) {
					del, _ := cmd.Flags().GetBool("delete")
					entries := readEntries()
					f, _ := os.Create(configFile)
					defer f.Close()
					for _, e := range entries {
						if e.Src == args[0] {
							fmt.Println("removed", args[0])
							if del {
								os.Remove(expand(args[0]))
							}
							continue
						}
						fmt.Fprintf(f, "%s -> %s\n", e.Src, e.Tgt)
					}
				},
			}
			cmd.Flags().Bool("delete", false, "also delete the symlink from disk")
			return cmd
		}(),
	)

	root.Execute()
}
