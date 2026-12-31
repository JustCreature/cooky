package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

const maxPhoto = 12 << 20 // bytes of a request; base64 makes photos a third larger

type photoInput struct {
	Body struct {
		Photo []byte `json:"photo" minLength:"1" doc:"JPEG, PNG or WebP picture, base64 encoded"`
	}
}

type barcodeInput struct {
	Body struct {
		Barcode string `json:"barcode" pattern:"^[0-9]{8,14}$"`
	}
}

type estimateInput struct {
	Body struct {
		Name string `json:"name" minLength:"2" maxLength:"120"`
	}
}

type scanOutput struct {
	Body domain.ScanResult
}

type uploadOutput struct {
	Body struct {
		Name string `json:"name"`
	}
}

type uploadInput struct {
	Name  string `path:"name"`
	Large bool   `query:"large" doc:"The copy on which people can read a label, when there is one"`
}

func registerScanner(api huma.API, scanner *service.Scanner, uploads *service.Uploads) {
	tags := []string{"Fridge"}
	scan := func(result domain.ScanResult, err error) (*scanOutput, error) { return &scanOutput{Body: result}, err }

	register(api, huma.Operation{
		OperationID: "scan-photo", Method: http.MethodPost, Path: "/api/fridge/scan", Tags: tags,
		Summary:     "Recognise a product on a photo of its barcode or nutrition table",
		Description: "Returns a suggestion with one package more and saves nothing. Compares the label, which Gemini reads, with the barcode in Open Food Facts.",
		Errors:      []int{http.StatusServiceUnavailable}, MaxBodyBytes: maxPhoto,
	}, func(ctx context.Context, in *photoInput) (*scanOutput, error) {
		return scan(scanner.Photo(ctx, in.Body.Photo))
	})

	register(api, huma.Operation{
		OperationID: "scan-barcode", Method: http.MethodPost, Path: "/api/fridge/barcode", Tags: tags,
		Summary: "Look up a product by the digits of its barcode, without changing anything", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *barcodeInput) (*scanOutput, error) {
		return scan(scanner.Barcode(ctx, in.Body.Barcode))
	})

	register(api, huma.Operation{
		OperationID: "estimate-nutrition", Method: http.MethodPost, Path: "/api/fridge/estimate", Tags: tags,
		Summary: "Typical nutrition values per 100 g of a single product without a label, such as carrots. Not for a meal", Errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, in *estimateInput) (*scanOutput, error) {
		return scan(scanner.Estimate(ctx, in.Body.Name))
	})

	register(api, huma.Operation{
		OperationID: "upload-picture", Method: http.MethodPost, Path: "/api/uploads", Tags: tags,
		Summary: "Store a picture of a product, to save it with that", DefaultStatus: http.StatusCreated, MaxBodyBytes: maxPhoto,
	}, func(_ context.Context, in *photoInput) (*uploadOutput, error) {
		name, err := uploads.SavePhoto(in.Body.Photo)
		out := &uploadOutput{}
		out.Body.Name = name
		return out, err
	})

	register(api, huma.Operation{
		OperationID: "get-picture", Method: http.MethodGet, Path: "/api/uploads/{name}", Tags: tags,
		Summary: "A stored picture", Errors: []int{http.StatusNotFound}, Responses: pictureResponse("image/jpeg"),
	}, func(_ context.Context, in *uploadInput) (*imageOutput, error) {
		img, err := uploads.Open(in.Name, in.Large)
		// A new picture gets a new name, so browsers may keep this one forever.
		return &imageOutput{ContentType: img.ContentType, CacheControl: "private, max-age=31536000, immutable", Body: img.Data}, err
	})
}

func pictureResponse(contentType string) map[string]*huma.Response {
	return map[string]*huma.Response{"200": {
		Description: "The file",
		Content: map[string]*huma.MediaType{
			contentType: {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}},
		},
	}}
}
