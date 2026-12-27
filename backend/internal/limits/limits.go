// Package limits holds the free-plan caps for Signing.co.za.
// They live in one place so a later per-business raise can change ForBusiness
// without hunting through save, invite, keys, packages, AI and the editor.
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

	// DefaultMaxActiveTemplates is the most active templates one business may keep.
	// Archived templates do not use up this allowance.
	DefaultMaxActiveTemplates = 100

	// DefaultMaxMembers is the most members one business may have, counting
	// paused members and pending invitations.
	DefaultMaxMembers = 100

	// DefaultMaxBusinessesPerPerson is the most businesses one person may belong to.
	DefaultMaxBusinessesPerPerson = 10

	// DefaultMaxActiveAPIKeys is the most active API keys one business may have.
	DefaultMaxActiveAPIKeys = 10

	// DefaultAPICallsPerMinute is the most API-key calls one business may make
	// in a minute. Signed-in website traffic is not counted here.
	DefaultAPICallsPerMinute = 200

	// DefaultAuthSendsPerHour is the most verification codes or sign-in links
	// one recipient or one account may ask for in an hour.
	DefaultAuthSendsPerHour = 5

	// DefaultAuthSendsPerIPPerHour is a spray guard: one connection may ask
	// for this many codes or links in an hour, across many addresses.
	DefaultAuthSendsPerIPPerHour = 60

	// DefaultMaxAIRequestsPerDay is the most Helper and Clients AI requests
	// one business may make in a UTC day. The weekly Clients tidy does not
	// use this allowance.
	DefaultMaxAIRequestsPerDay = 100

	// DefaultMaxTemplatesPerPackage is the most agreements one package may hold.
	DefaultMaxTemplatesPerPackage = 10
)

// Limits is the set of caps that apply to one business.
type Limits struct {
	MaxPages               int
	MaxPictures            int
	MaxActiveTemplates     int
	MaxMembers             int
	MaxBusinessesPerPerson int
	MaxActiveAPIKeys       int
	APICallsPerMinute      int
	AuthSendsPerHour       int
	AuthSendsPerIPPerHour  int
	MaxAIRequestsPerDay    int
	MaxTemplatesPerPackage int
}

// ForBusiness returns the caps for a business. Today every business uses the
// defaults. Later a per-business raise can read fields on the business record.
func ForBusiness(b store.Business) Limits {
	_ = b
	return Defaults()
}

// Defaults returns the caps used when no business is loaded.
func Defaults() Limits {
	return Limits{
		MaxPages:               DefaultMaxPages,
		MaxPictures:            DefaultMaxPictures,
		MaxActiveTemplates:     DefaultMaxActiveTemplates,
		MaxMembers:             DefaultMaxMembers,
		MaxBusinessesPerPerson: DefaultMaxBusinessesPerPerson,
		MaxActiveAPIKeys:       DefaultMaxActiveAPIKeys,
		APICallsPerMinute:      DefaultAPICallsPerMinute,
		AuthSendsPerHour:       DefaultAuthSendsPerHour,
		AuthSendsPerIPPerHour:  DefaultAuthSendsPerIPPerHour,
		MaxAIRequestsPerDay:    DefaultMaxAIRequestsPerDay,
		MaxTemplatesPerPackage: DefaultMaxTemplatesPerPackage,
	}
}

// ForPerson returns the caps that apply to a person rather than one business.
func ForPerson() Limits {
	return Defaults()
}
