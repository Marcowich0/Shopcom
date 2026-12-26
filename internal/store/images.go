package store

import "time"

// Image is a picture from a shop. Data is nil until it has been downloaded.
type Image struct {
	ID          int64
	SourceURL   string
	ContentType string
	Data        []byte
	FailedAt    time.Time // when the last download failed
}

func scanImage(scan func(...any) error) (Image, error) {
	var i Image
	err := scan(&i.ID, &i.SourceURL, &i.ContentType, &i.Data, ms{&i.FailedAt})
	return i, err
}

// ImageFor returns the ID of the picture at sourceURL, which is added if it is new.
func (t *Tx) ImageFor(sourceURL string) (int64, error) {
	if err := t.exec(`INSERT INTO images (source_url) VALUES (?) ON CONFLICT DO NOTHING`, sourceURL); err != nil {
		return 0, err
	}
	return one(t, scanInt, `SELECT id FROM images WHERE source_url = ?`, sourceURL)
}

// Image returns a picture.
func (t *Tx) Image(id int64) (Image, error) {
	return one(t, scanImage, `SELECT id, source_url, content_type, data, failed_at FROM images WHERE id = ?`, id)
}

// FailedImages returns the IDs of the pictures that could not be downloaded.
func (t *Tx) FailedImages() (map[int64]bool, error) {
	ids, err := list(t, scanInt, `SELECT id FROM images WHERE failed_at IS NOT NULL`)
	failed := make(map[int64]bool, len(ids))
	for _, id := range ids {
		failed[id] = true
	}
	return failed, err
}

// SaveImage stores a downloaded picture.
func (t *Tx) SaveImage(id int64, contentType string, data []byte) error {
	return t.change(`UPDATE images SET content_type = ?, data = ?, failed_at = NULL WHERE id = ?`, contentType, data, id)
}

// FailImage records that a download failed.
func (t *Tx) FailImage(id int64, when time.Time) error {
	return t.exec(`UPDATE images SET failed_at = ? WHERE id = ? AND data IS NULL`, at(when), id)
}

// RetryImages forgets the downloads that failed before a time, so they are tried again.
func (t *Tx) RetryImages(before time.Time) error {
	return t.exec(`UPDATE images SET failed_at = NULL WHERE failed_at < ?`, at(before))
}

// DeleteUnusedImages removes the pictures that nothing shows any more.
func (t *Tx) DeleteUnusedImages() error {
	return t.exec(`DELETE FROM images WHERE NOT EXISTS (SELECT 1 FROM items WHERE image_id = images.id)
		AND NOT EXISTS (SELECT 1 FROM offers WHERE image_id = images.id)
		AND NOT EXISTS (SELECT 1 FROM variants WHERE image_id = images.id)
		AND NOT EXISTS (SELECT 1 FROM purchase_lines WHERE image_id = images.id)
		AND NOT EXISTS (SELECT 1 FROM share_lines WHERE image_id = images.id)`)
}
