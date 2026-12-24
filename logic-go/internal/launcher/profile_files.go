package launcher

import (
	"os"
)

func writeProfileConfigFile(cfg *launcherConfig, state *launcherState) error {
	if cfg.profileText == nil {
		return nil
	}
	return writeOwnedFile(cfg.profileConfig, *cfg.profileText)
}

func removeProfileConfigFile(cfg *launcherConfig, stderr ioWriter) {
	fi, err := lstatOrNil(cfg.profileConfig)
	if err != nil {
		return
	}
	if fi == nil {
		return
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || !sameUID(fi) {
		windowWarn(stderr, "refusing unsafe managed profile config path: "+cfg.profileConfig)
		return
	}
	if err := os.Remove(cfg.profileConfig); err != nil {
		windowWarn(stderr, "cannot remove managed profile config: "+errnoCode(err))
	}
}

type ioWriter interface {
	Write(p []byte) (int, error)
}
