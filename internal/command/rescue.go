package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/rescue"
)

// serverComment is where a key file names the servers its owner trusts to
// have made the copies.
const serverComment = "# main server: "

// rescueCommand opens members' locked data on the rescuer's own computer: the
// secret key never leaves it (FEDERATION §5).
func rescueCommand(in io.Reader, out io.Writer) *cli.Command {
	return &cli.Command{
		Name:  "rescue",
		Usage: "open members' data after a community has moved; run it on your own computer",
		Commands: []*cli.Command{{
			Name:      "open",
			Usage:     "go through the requests, one by one",
			ArgsUsage: "CODE",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "key", Usage: "file with the secret rescue key", Required: true},
				&cli.StringFlag{Name: "server", Usage: "code of the server that made the copies, if the key file does not have it"},
			},
			Action: func(ctx context.Context, cmd *cli.Command) error {
				if cmd.Args().Len() != 1 {
					return errors.New("give the code from the new server's page")
				}
				code, err := app.ParseRescueCode(cmd.Args().First())
				if err != nil {
					return err
				}
				keys, err := readKeys(cmd.String("key"))
				if err != nil {
					return err
				}
				trusted, err := trustedServers(cmd.String("key"))
				if err != nil {
					return err
				}
				if s := cmd.String("server"); s != "" {
					trusted = append(trusted, s)
				}
				return rescue.Run(ctx, rescue.Options{Code: code, Keys: keys, Trusted: trusted, In: in, Out: out})
			},
		}},
	}
}

func trustedServers(name string) ([]string, error) {
	data, err := os.ReadFile(name) //nolint:gosec // the operator names the file
	if err != nil {
		return nil, fmt.Errorf("open rescue key: %w", err)
	}
	var out []string
	for line := range strings.Lines(string(data)) {
		if s, ok := strings.CutPrefix(strings.TrimSpace(line), strings.TrimSpace(serverComment)); ok {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out, nil
}
