package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/urfave/cli/v3"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/rescue"
	"github.com/maniack/gorage/internal/store"
)

// rescueKeyCommand makes a key pair in the standard age format, so a file can
// be opened with the age tool as well. It needs no server.
func rescueKeyCommand(out io.Writer) *cli.Command {
	return &cli.Command{
		Name:  "rescue-key",
		Usage: "keys that open community exports; run it on your own computer",
		Commands: []*cli.Command{{
			Name:      "create",
			Usage:     "write a new secret key to FILE and print its public key",
			ArgsUsage: "FILE",
			Flags:     []cli.Flag{&cli.StringFlag{Name: "server", Usage: "code of the main server, shown on the community's Backup page; lets the program recognise its copies later"}},
			Action: func(_ context.Context, cmd *cli.Command) error {
				if cmd.Args().Len() != 1 {
					return errors.New("give one file name for the key")
				}
				key, err := age.GenerateHybridIdentity()
				if err != nil {
					return fmt.Errorf("generate key: %w", err)
				}
				// Never over an existing key: exports made for it would be lost.
				f, err := os.OpenFile(cmd.Args().First(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
				if err != nil {
					return fmt.Errorf("create key file: %w", err)
				}
				server := ""
				if s := strings.TrimSpace(cmd.String("server")); s != "" {
					server = serverComment + rescue.Printable(s) + "\n"
				}
				_, err = fmt.Fprintf(f, "# gorage rescue key: opens community exports. Keep it secret and do not lose it.\n# public key: %s\n%s%s\n", key.Recipient(), server, key)
				if err := errors.Join(err, f.Close()); err != nil {
					return fmt.Errorf("write key file: %w", err)
				}
				_, err = fmt.Fprintln(out, key.Recipient())
				return err
			},
		}},
	}
}

func communityCommand(cfg *Config, requireDB cli.BeforeFunc, in io.Reader, out io.Writer, logger func() *slog.Logger) *cli.Command {
	withStores := func(ctx context.Context, migrate bool, fn func(*store.DB, *media.Store) error) error {
		db, err := store.Open(ctx, cfg.db())
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Ping(ctx); err != nil {
			return store.Redact(err, cfg.DBDSN)
		}
		if migrate {
			m, err := store.NewMigrator(db, logger())
			if err != nil {
				return err
			}
			if _, err := m.Up(ctx); err != nil {
				return store.Redact(err, cfg.DBDSN)
			}
		}
		blobs, err := media.OpenStore(cfg.BlobURL)
		if err != nil {
			return err
		}
		defer blobs.Close()
		return store.Redact(fn(db, blobs), cfg.DBDSN)
	}
	report := func(ctx context.Context, msg string, s portable.Summary) {
		logger().InfoContext(ctx, msg, "members", s.Members, "listings", s.Listings, "photos", s.Photos,
			"conversations", s.Conversations, "deals", s.Deals, "missing_photos", s.MissingPhotos)
	}
	return &cli.Command{
		Name:   "community",
		Usage:  "move a community to another server",
		Before: requireDB,
		Commands: []*cli.Command{
			{
				Name:  "export",
				Usage: "write a community to an encrypted file; the server may keep running",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "community", Usage: "the community's short name (slug)", Required: true},
					&cli.StringSliceFlag{Name: "to", Usage: "public rescue key (age1...) that will open the file; repeatable", Required: true},
					&cli.StringFlag{Name: "file", Usage: "file to create; - for standard output", Value: "-"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					var to []age.Recipient
					for _, s := range cmd.StringSlice("to") {
						r, err := age.ParseHybridRecipient(s)
						if err != nil {
							// The value is not quoted: it may be a secret key given by mistake.
							return errors.New("--to must be a public key that starts with age1")
						}
						to = append(to, r)
					}
					return withStores(ctx, false, func(db *store.DB, blobs *media.Store) error {
						c, err := db.CommunityBySlug(ctx, cmd.String("community"))
						if err != nil {
							return fmt.Errorf("community %q: %w", cmd.String("community"), err)
						}
						return writeOutput(cmd.String("file"), out, func(w io.Writer) error {
							sum, err := portable.Export(ctx, db, blobs, c.ID, to, w, time.Now())
							if err == nil {
								report(ctx, "community exported", sum)
							}
							return err
						})
					})
				},
			},
			{
				Name:  "restore",
				Usage: "add an exported community to this server; one that is already here is left alone",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "key", Usage: "file with the secret rescue key", Required: true},
					&cli.StringFlag{Name: "file", Usage: "exported file; - for standard input", Value: "-"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					keys, err := readKeys(cmd.String("key"))
					if err != nil {
						return err
					}
					src := in
					if name := cmd.String("file"); name != "-" {
						f, err := os.Open(name) //nolint:gosec // the operator names the file
						if err != nil {
							return fmt.Errorf("open export: %w", err)
						}
						defer f.Close()
						src = f
					}
					return withStores(ctx, true, func(db *store.DB, blobs *media.Store) error {
						sum, err := portable.Restore(ctx, db, blobs, keys, src)
						if err != nil {
							return err
						}
						if sum.AlreadyPresent {
							logger().InfoContext(ctx, "the community is already here, nothing changed")
							return nil
						}
						report(ctx, "community restored", sum)
						return nil
					})
				},
			},
		},
	}
}

func readKeys(name string) ([]age.Identity, error) {
	f, err := os.Open(name) //nolint:gosec // the operator names the file
	if err != nil {
		return nil, fmt.Errorf("open rescue key: %w", err)
	}
	defer f.Close()
	keys, err := age.ParseIdentities(f)
	if err != nil {
		return nil, errors.New("the rescue key file is not valid") // the parser may quote the key
	}
	return keys, nil
}

// writeOutput gives a file its name only when it is complete.
func writeOutput(name string, stdout io.Writer, fn func(io.Writer) error) error {
	if name == "-" {
		return fn(stdout)
	}
	if _, err := os.Stat(name); err == nil {
		return fmt.Errorf("%s already exists", name)
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), ".gorage-export-*") // mode 0600
	if err != nil {
		return fmt.Errorf("create export: %w", err)
	}
	defer os.Remove(tmp.Name())
	if err := errors.Join(fn(tmp), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), name); err != nil {
		return fmt.Errorf("finish export: %w", err)
	}
	return nil
}
