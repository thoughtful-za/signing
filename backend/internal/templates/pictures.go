package templates

import (
	"context"
	"fmt"
	"strings"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/picture"
	"github.com/thoughtful-za/signing/internal/store"
)

func pendingPictureKey(businessID, id string) string {
	return "pic-pending/" + businessID + "/" + id
}

func templatePictureKey(businessID, templateID, id string) string {
	return "pic/" + businessID + "/" + templateID + "/" + id
}

// StorePendingPicture processes and stores a picture that a template can claim on save.
func StorePendingPicture(ctx context.Context, st store.Store, businessID string, raw []byte) (store.TemplatePicture, error) {
	proc, err := picture.ProcessTemplatePicture(raw)
	if err != nil {
		return store.TemplatePicture{}, err
	}
	id, err := crypto.RandomHex(8)
	if err != nil {
		return store.TemplatePicture{}, err
	}
	key := pendingPictureKey(businessID, id)
	if err := st.PutBlob(ctx, store.Blob{Key: key, ContentType: proc.ContentType, Bytes: proc.Bytes}); err != nil {
		return store.TemplatePicture{}, err
	}
	return store.TemplatePicture{
		ID: id, Key: key, ContentType: proc.ContentType,
		Width: proc.Width, Height: proc.Height, Bytes: len(proc.Bytes),
	}, nil
}

func loadPictureBlob(ctx context.Context, st store.Store, businessID, templateID, id string) (store.Blob, string, error) {
	if templateID != "" {
		key := templatePictureKey(businessID, templateID, id)
		if b, err := st.GetBlob(ctx, key); err == nil {
			return b, key, nil
		}
	}
	key := pendingPictureKey(businessID, id)
	b, err := st.GetBlob(ctx, key)
	return b, key, err
}

// LoadTemplatePictures loads the picture bytes a template needs to render.
func LoadTemplatePictures(ctx context.Context, st store.Store, t store.Template) []pdf.PictureAsset {
	ids := pdf.CollectPictureIDs(t.HeaderHTML, t.BodyHTML, t.FooterHTML)
	byID := map[string]store.TemplatePicture{}
	for _, p := range t.Pictures {
		byID[p.ID] = p
	}
	var out []pdf.PictureAsset
	for _, id := range ids {
		meta := byID[id]
		key := meta.Key
		if key == "" {
			key = templatePictureKey(t.BusinessID, t.ID, id)
		}
		b, err := st.GetBlob(ctx, key)
		if err != nil {
			b, _, err = loadPictureBlob(ctx, st, t.BusinessID, t.ID, id)
			if err != nil {
				continue
			}
		}
		ct := meta.ContentType
		if ct == "" {
			ct = b.ContentType
		}
		w, h := meta.Width, meta.Height
		out = append(out, pdf.PictureAsset{ID: id, Bytes: b.Bytes, ContentType: ct, Width: w, Height: h})
	}
	return out
}

func claimTemplatePictures(ctx context.Context, st store.Store, t *store.Template, maxPics int) error {
	ids := pdf.CollectPictureIDs(t.HeaderHTML, t.BodyHTML, t.FooterHTML)
	if len(ids) > maxPics {
		return fmt.Errorf("this template has %d pictures. A template can have at most %d pictures. Please remove some pictures and try again", len(ids), maxPics)
	}
	existing := map[string]store.TemplatePicture{}
	for _, p := range t.Pictures {
		existing[p.ID] = p
	}
	var claimed []store.TemplatePicture
	total := 0
	for _, id := range ids {
		blob, key, err := loadPictureBlob(ctx, st, t.BusinessID, t.ID, id)
		if err != nil {
			if prev, ok := existing[id]; ok {
				blob, err = st.GetBlob(ctx, prev.Key)
				key = prev.Key
			}
		}
		if err != nil {
			return fmt.Errorf("a picture in this template is missing. Please add it again")
		}
		proc := picture.Processed{Bytes: blob.Bytes, ContentType: blob.ContentType}
		if meta, ok := existing[id]; ok && meta.Width > 0 {
			proc.Width, proc.Height = meta.Width, meta.Height
		}
		if proc.Width < 1 || proc.Height < 1 {
			if re, err := picture.ProcessTemplatePicture(blob.Bytes); err == nil {
				proc = re
			}
		}
		dest := templatePictureKey(t.BusinessID, t.ID, id)
		if key != dest {
			if err := st.PutBlob(ctx, store.Blob{Key: dest, ContentType: proc.ContentType, Bytes: proc.Bytes}); err != nil {
				return err
			}
		}
		claimed = append(claimed, store.TemplatePicture{
			ID: id, Key: dest, ContentType: proc.ContentType,
			Width: proc.Width, Height: proc.Height, Bytes: len(proc.Bytes),
		})
		total += len(proc.Bytes)
	}
	if total > limits.PicturesTotalMaxBytes {
		if err := shrinkClaimedPictures(ctx, st, claimed); err != nil {
			return err
		}
		total = 0
		for _, p := range claimed {
			total += p.Bytes
		}
		if total > limits.PicturesTotalMaxBytes {
			return fmt.Errorf("the pictures in this template are too large together. Please use fewer or smaller pictures")
		}
	}
	t.Pictures = claimed
	return nil
}

func shrinkClaimedPictures(ctx context.Context, st store.Store, pics []store.TemplatePicture) error {
	for i := range pics {
		b, err := st.GetBlob(ctx, pics[i].Key)
		if err != nil {
			return err
		}
		proc, err := picture.Recompress(picture.Processed{
			Bytes: b.Bytes, ContentType: pics[i].ContentType, Width: pics[i].Width, Height: pics[i].Height,
		}, 900, 80<<10, 58)
		if err != nil {
			return err
		}
		if err := st.PutBlob(ctx, store.Blob{Key: pics[i].Key, ContentType: proc.ContentType, Bytes: proc.Bytes}); err != nil {
			return err
		}
		pics[i].ContentType = proc.ContentType
		pics[i].Width = proc.Width
		pics[i].Height = proc.Height
		pics[i].Bytes = len(proc.Bytes)
	}
	return nil
}

// CheckTemplateSendable refuses a new package when a saved template is over the page limit.
func CheckTemplateSendable(ctx context.Context, st store.Store, t store.Template, biz store.Business) error {
	lim := limits.ForBusiness(biz)
	return checkTemplatePages(t, LoadTemplatePictures(ctx, st, t), lim.MaxPages)
}

func checkTemplatePages(t store.Template, pics []pdf.PictureAsset, maxPages int) error {
	n, err := pdf.CountTemplatePages(pdf.RenderInput{
		Title:                     t.Name,
		HeaderHTML:                t.HeaderHTML,
		BodyHTML:                  t.BodyHTML,
		FooterHTML:                t.FooterHTML,
		Fields:                    t.Fields,
		RequireInitialsEveryPage:  t.RequireInitialsEveryPage,
		InitialsCorner:            t.InitialsCorner,
		ExcludeFinalSignaturePage: true,
		Pictures:                  pics,
	})
	if err != nil {
		return err
	}
	if n > maxPages {
		return pdf.PageLimitError(n, maxPages)
	}
	return nil
}

func pictureCountError(n, max int) error {
	return fmt.Errorf("this template has %d pictures. A template can have at most %d pictures. Please remove some pictures and try again", n, max)
}

func sanitizeTemplateHTML(t *store.Template) {
	t.HeaderHTML = pdf.SanitizeHTML(t.HeaderHTML)
	t.BodyHTML = pdf.SanitizeHTML(t.BodyHTML)
	t.FooterHTML = pdf.SanitizeHTML(t.FooterHTML)
}

func hasRemotePicture(html string) bool {
	low := strings.ToLower(html)
	return strings.Contains(low, "<img") && (strings.Contains(low, "http://") || strings.Contains(low, "https://") || strings.Contains(low, "src="))
}
