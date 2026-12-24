package launcher

import (
	"fmt"
	"os"

	"github.com/rmc8/gomp-t3/internal/cli"
	"github.com/rmc8/gomp-t3/internal/symlink"
	"github.com/rmc8/gomp-t3/internal/updater"
	"github.com/rmc8/gomp-t3/internal/version"
)

func Run(argv []string) int {
	parsed, err := cli.ParseArgs(argv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[gomp-t3] Launch refused: %s\n", err.Error())
		return 1
	}
	switch parsed.Action {
	case "version":
		info, ok := cli.ShimVersionInfo(version.Version)
		if !ok {
			return 1
		}
		fmt.Println(info.PiBase)
		fmt.Printf("gomp-t3 %s (Pi-compatible shim)\n", info.Full)
		return 0
	case "help":
		fmt.Print(helpText)
		return 0
	case "update":
		exe, _ := os.Executable()
		result := updater.UpdateSelf(updater.UpdateOptions{Run: parsed.Options.Yes, ExecPath: exe})
		for _, line := range result.Lines {
			fmt.Println(line)
		}
		return result.ExitCode
	case "setup-symlink":
		res := symlink.SetupSessionSymlink(false)
		if res.Success {
			return 0
		}
		return 1
	case "check":
		return runCheck()
	default:
		return runProxy(parsed)
	}
}
