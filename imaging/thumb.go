package imaging

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/disintegration/imaging"
)

func GenerateThumbnail(srcPath, thumbDir string, width int) error {
	if err := os.MkdirAll(thumbDir, 0755); err != nil {
		return fmt.Errorf("create thumb dir: %w", err)
	}

	src, err := imaging.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open image: %w", err)
	}

	thumb := imaging.Resize(src, width, 0, imaging.Lanczos)

	filename := filepath.Base(srcPath)
	destPath := filepath.Join(thumbDir, filename)

	if err := imaging.Save(thumb, destPath); err != nil {
		return fmt.Errorf("save thumbnail: %w", err)
	}

	return nil
}
