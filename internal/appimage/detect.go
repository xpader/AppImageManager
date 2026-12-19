package appimage

import (
	"errors"
	"os"
	"strings"
)

// Kind is the AppImage format version of a file.
type Kind int

const (
	KindUnknown Kind = iota
	KindType1
	KindType2
)

func (k Kind) String() string {
	switch k {
	case KindType1:
		return "Type 1"
	case KindType2:
		return "Type 2"
	default:
		return "Unknown"
	}
}

var (
	// ErrNotAppImage means the file is not an ELF binary at all.
	ErrNotAppImage = errors.New("not an AppImage (no ELF header)")
	// ErrNotExtractable means the runtime does not support --appimage-extract.
	ErrNotExtractable = errors.New("AppImage runtime does not support --appimage-extract")
)

var elfMagic = []byte{0x7f, 'E', 'L', 'F'}

// Detect reads the AppImage magic bytes (offset 8: "AI" + version byte).
// A file with a valid ELF header but no magic is reported as KindUnknown:
// many are still extractable Type 2 images.
func Detect(path string) (Kind, error) {
	f, err := os.Open(path)
	if err != nil {
		return KindUnknown, err
	}
	defer f.Close()

	head := make([]byte, 12)
	n, err := f.Read(head)
	if err != nil && n == 0 {
		return KindUnknown, err
	}
	head = head[:n]

	if len(head) < 4 || string(head[:4]) != string(elfMagic) {
		return KindUnknown, ErrNotAppImage
	}
	if len(head) >= 11 && head[8] == 'A' && head[9] == 'I' {
		switch head[10] {
		case 1:
			return KindType1, nil
		case 2:
			return KindType2, nil
		}
	}
	return KindUnknown, nil
}

// LooksLikeAppImage reports whether the file name carries an .AppImage
// extension (case-insensitive).
func LooksLikeAppImage(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".appimage")
}

// EnsureExecutable adds owner/group/other execute bits, mirroring what the
// install step needs before running the embedded runtime.
func EnsureExecutable(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	mode := st.Mode().Perm()
	if mode&0o111 == 0o111 {
		return nil
	}
	return os.Chmod(path, mode|0o755)
}
