package applications

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"

	"hello/internal/database/sqlc"
)

const campaignImageLimit = 256 << 10

var errCampaignImage = errors.New("choose a valid JPG or PNG under 256 KB and up to 1600 pixels per side")
var errCampaignImageUnavailable = errors.New("campaign images are available for Kaiapps staging")

func parseCampaignImage(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(campaignImageLimit) {
		return nil, errCampaignImage
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(data) > campaignImageLimit {
		return nil, errCampaignImage
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") ||
		config.Width < 1 || config.Width > 1600 || config.Height < 1 || config.Height > 1600 {
		return nil, errCampaignImage
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return nil, errCampaignImage
	}
	return data, nil
}

func (input *campaignDraftInput) readImage() error {
	if input.Image == nil {
		return nil
	}
	var err error
	input.imageBytes, err = parseCampaignImage(*input.Image)
	return err
}

func permitCampaignImage(ctx context.Context, q *sqlc.Queries, appID int64, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	enabled, err := q.CampaignImagesEnabled(ctx, appID)
	if err != nil {
		return err
	}
	if !enabled {
		return errCampaignImageUnavailable
	}
	return nil
}
