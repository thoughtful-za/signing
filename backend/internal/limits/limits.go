// Package limits holds the template and picture caps for Signing.co.za.
// They live in one place so a later per-business raise can change ForBusiness
// without hunting through save, import and the editor.
package limits

import "github.com/thoughtful-za/signing/internal/store"

const (
	// DefaultMaxPages is the most A4 pages a template may have, counted the
	// way the PDF renderer lays the document out, excluding the signing record.
	DefaultMaxPages = 50

	// DefaultMaxPictures is the most pictures one template may contain.
	// The business logo is separate and does not count toward this number.
	DefaultMaxPictures = 20

	// PictureLongSide is the longest side, in pixels, after a template picture
	// is downscaled on the server.
	PictureLongSide = 1200

	// PictureMaxBytes is the largest stored size of one template picture.
	PictureMaxBytes = 180 << 10 // 180 KB

	// PicturesTotalMaxBytes is the largest combined stored size of all
	// pictures in one template. When 20 pictures would pass this, they are
	// compressed more firmly.
	PicturesTotalMaxBytes = 1600 << 10 // 1.6 MB

	// PictureUploadMaxBytes is the largest picture file a person may upload
	// before the server downscales it.
	PictureUploadMaxBytes = 4 << 20

	// LogoLongSide is the longest side of a stored business logo.
	LogoLongSide = 800

	// LogoMaxBytes is the largest stored business logo.
	LogoMaxBytes = 120 << 10

	// LogoUploadMaxBytes is the largest logo file accepted before processing.
	LogoUploadMaxBytes = 4 << 20
)

// Limits is the set of caps that apply to one business.
type Limits struct {
	MaxPages     int
	MaxPictures  int
}

// ForBusiness returns the caps for a business. Today every business uses the
// defaults. Later a per-business raise can read fields on the business record.
func ForBusiness(b store.Business) Limits {
	_ = b
	return Limits{
		MaxPages:    DefaultMaxPages,
		MaxPictures: DefaultMaxPictures,
	}
}

// Defaults returns the caps used when no business is loaded.
func Defaults() Limits {
	return ForBusiness(store.Business{})
}
