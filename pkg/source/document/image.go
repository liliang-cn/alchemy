package document

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// maxStandaloneImageBytes caps standalone image input so a giant upload cannot
// exhaust memory before being handed to an OCR model.
const maxStandaloneImageBytes = 32 << 20

// readImage reads a standalone raster image (PNG, JPEG, WebP). When opts.OCR is
// supplied, the image is sent for OCR and returned as a single Page with
// Locator "image". When opts.OCR is nil, the image is honestly reported in
// Result.Unread with empty Text and nil error (§5).
func readImage(ctx context.Context, source string, r io.Reader, opts Options) (Result, error) {
	data, err := io.ReadAll(cancellable{ctx: ctx, r: io.LimitReader(r, maxStandaloneImageBytes+1)})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
			return Result{}, err
		}
		return Result{}, fmt.Errorf("read %s: %w", source, err)
	}
	if int64(len(data)) > maxStandaloneImageBytes {
		return Result{}, fmt.Errorf("read %s: image exceeds %d byte limit", source, maxStandaloneImageBytes)
	}

	mediaType := detectImageMediaType(data)
	if mediaType == "" {
		return Result{}, fmt.Errorf("read %s: %w", source, ErrNotText)
	}

	if opts.OCR == nil {
		return Result{
			Unread: []alchemy.Unread{{
				Source:  source,
				Locator: "image",
				Reason:  "image source and no OCR model was supplied",
			}},
		}, nil
	}

	res := Result{
		ModelCalls: []alchemy.ModelCall{{
			Model: opts.OCR.Name(),
			Stage: "ocr",
			Calls: 1,
		}},
	}
	text, err := opts.OCR.Recognize(ctx, data, mediaType)
	if err != nil {
		res.Unread = append(res.Unread, alchemy.Unread{
			Source:  source,
			Locator: "image",
			Reason:  "image OCR failed: " + err.Error(),
		})
		return res, nil
	}
	if strings.TrimSpace(text) == "" {
		res.Unread = append(res.Unread, alchemy.Unread{
			Source:  source,
			Locator: "image",
			Reason:  "image OCR returned no text",
		})
		return res, nil
	}
	res.Text, res.Pages = assemblePages([]Page{{
		Locator: "image",
		Text:    text,
	}})
	return res, nil
}
