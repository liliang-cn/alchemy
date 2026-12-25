package document

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

func TestReadStandaloneImagesBySignature(t *testing.T) {
	cases := []struct {
		name      string
		source    string
		data      []byte
		wantMedia string
	}{
		{
			name:      "png",
			source:    "schematic.bin", // content-first detection ignores extension
			data:      append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("pngpayload")...),
			wantMedia: "image/png",
		},
		{
			name:      "jpeg",
			source:    "photo.jpg",
			data:      []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'},
			wantMedia: "image/jpeg",
		},
		{
			name:      "webp",
			source:    "diagram.webp",
			data:      []byte("RIFF\x24\x00\x00\x00WEBPVP8 payload"),
			wantMedia: "image/webp",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/without OCR reports honest Unread", func(t *testing.T) {
			res, err := Read(context.Background(), tc.source, bytes.NewReader(tc.data), nil)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if res.Text != "" {
				t.Fatalf("Text = %q, want empty", res.Text)
			}
			if len(res.Pages) != 0 {
				t.Fatalf("Pages = %+v, want empty", res.Pages)
			}
			want := alchemy.Unread{
				Source:  tc.source,
				Locator: "image",
				Reason:  "image source and no OCR model was supplied",
			}
			if len(res.Unread) != 1 || res.Unread[0] != want {
				t.Fatalf("Unread = %+v, want %+v", res.Unread, want)
			}
		})

		t.Run(tc.name+"/with OCR returns Page and ModelCall", func(t *testing.T) {
			ocr := &fakeOCR{text: "Part No. 42-A"}
			res, err := Read(context.Background(), tc.source, bytes.NewReader(tc.data), ocr)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if res.Text != "Part No. 42-A" {
				t.Fatalf("Text = %q, want Part No. 42-A", res.Text)
			}
			if len(res.Unread) != 0 {
				t.Fatalf("unexpected Unread: %+v", res.Unread)
			}
			if len(res.Pages) != 1 {
				t.Fatalf("Pages = %+v, want 1 page", res.Pages)
			}
			p := res.Pages[0]
			if p.Locator != "image" || p.Text != "Part No. 42-A" || p.Start != 0 || p.End != len(res.Text) {
				t.Fatalf("Page = %+v", p)
			}
			if len(res.ModelCalls) != 1 || res.ModelCalls[0] != (alchemy.ModelCall{Model: "fake-ocr", Stage: "ocr", Calls: 1}) {
				t.Fatalf("ModelCalls = %+v", res.ModelCalls)
			}
			if len(ocr.media) != 1 || ocr.media[0] != tc.wantMedia {
				t.Fatalf("mediaType = %v, want %q", ocr.media, tc.wantMedia)
			}
			if !bytes.Equal(ocr.pages[0], tc.data) {
				t.Fatalf("OCR received modified bytes")
			}
		})
	}
}

func TestReadStandaloneImageOCRFailureAndEmptyOutput(t *testing.T) {
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("fake")...)

	t.Run("OCR error becomes Unread and records ModelCall", func(t *testing.T) {
		ocr := &fakeOCR{err: errors.New("timeout")}
		res, err := Read(context.Background(), "label.png", bytes.NewReader(png), ocr)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if res.Text != "" || len(res.Pages) != 0 {
			t.Fatalf("expected empty text/pages, got text=%q pages=%+v", res.Text, res.Pages)
		}
		if len(res.Unread) != 1 || res.Unread[0].Locator != "image" || !strings.Contains(res.Unread[0].Reason, "timeout") {
			t.Fatalf("Unread = %+v", res.Unread)
		}
		if len(res.ModelCalls) != 1 || res.ModelCalls[0].Calls != 1 {
			t.Fatalf("ModelCalls = %+v", res.ModelCalls)
		}
	})

	t.Run("OCR blank output becomes Unread and records ModelCall", func(t *testing.T) {
		ocr := &fakeOCR{text: "   \n\t "}
		res, err := Read(context.Background(), "blank.png", bytes.NewReader(png), ocr)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if res.Text != "" || len(res.Pages) != 0 {
			t.Fatalf("expected empty text/pages, got text=%q pages=%+v", res.Text, res.Pages)
		}
		if len(res.Unread) != 1 || res.Unread[0].Locator != "image" {
			t.Fatalf("Unread = %+v", res.Unread)
		}
		if len(res.ModelCalls) != 1 || res.ModelCalls[0].Calls != 1 {
			t.Fatalf("ModelCalls = %+v", res.ModelCalls)
		}
	})
}
