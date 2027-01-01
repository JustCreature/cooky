package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type productsOutput struct {
	Body []domain.Product `nullable:"false"`
}

type productOutput struct {
	Body domain.Product
}

type createProductInput struct {
	Body ProductBody
}

// ProductBody is a product with the origin of its nutrition. It is exported, because Huma leaves out embedded types that are not.
type ProductBody struct {
	domain.ProductDraft
	Source     string   `json:"source,omitempty" enum:"manual,shopping,off,label,estimate" default:"manual" doc:"Where the nutrition comes from: a person, nowhere yet (shopping), Open Food Facts, a nutrition table on a photo, or an estimate"`
	Confidence *int     `json:"confidence,omitempty" minimum:"0" maximum:"100" doc:"How reliable the nutrition is, in percent; always 100 for manual"`
	Photos     []string `json:"photos,omitempty" maxItems:"30" doc:"All uploaded photos that show it, next to its image"`
}

func (b ProductBody) origin() domain.Origin {
	return domain.Origin{Source: b.Source, Confidence: b.Confidence}
}

type updateProductInput struct {
	ID   int64 `path:"id"`
	Body struct {
		ProductBody
		PackageName string `json:"package_name,omitempty" maxLength:"120" doc:"Another name of the product, to recognise it later"`
		Scanned     bool   `json:"scanned,omitempty" doc:"These are the details that a scan has suggested. Their quantity already contains what was checked off the shopping list just before"`
	}
}

type changeProductInput struct {
	ID   int64 `path:"id"`
	Body domain.ProductChange
}

type photosOutput struct {
	Body []domain.ProductPhoto `nullable:"false"`
}

type productPhotoOutput struct {
	Body domain.ProductPhoto
}

type addProductPhotoInput struct {
	ID int64 `path:"id"`
	photoInput
}

type productPhotoInput struct {
	ID    int64 `path:"id"`
	Photo int64 `path:"photo"`
}

type stockInput struct {
	ID   int64 `path:"id"`
	Body struct {
		StockStatus string   `json:"stock_status,omitempty" enum:"have,low,out"`
		Quantity    *float64 `json:"quantity,omitempty" minimum:"0" maximum:"1000000" doc:"How much is left, in the default_unit of the product"`
	}
}

type shoppingOutput struct {
	Body []domain.ShoppingItem `nullable:"false"`
}

type addShoppingInput struct {
	Body struct {
		Name          string `json:"name" minLength:"1" maxLength:"120"`
		Quantity      string `json:"quantity,omitempty" maxLength:"60"`
		StoreCategory string `json:"store_category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other" default:"other"`
	}
}

type updateShoppingInput struct {
	ID   int64 `path:"id"`
	Body struct {
		IsBought bool `json:"is_bought"`
	}
}

type updateShoppingItemsInput struct {
	Body struct {
		IDs      []int64 `json:"ids" minItems:"1" maxItems:"200"`
		IsBought bool    `json:"is_bought"`
	}
}

func registerFridge(api huma.API, svc *service.Fridge) {
	tags := []string{"Fridge"}

	register(api, huma.Operation{
		OperationID: "list-products", Method: http.MethodGet, Path: "/api/fridge/products", Tags: tags,
		Summary: "Everything in the fridge and pantry, by name",
	}, func(ctx context.Context, _ *struct{}) (*productsOutput, error) {
		list, err := svc.Products(ctx)
		return &productsOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "create-product", Method: http.MethodPost, Path: "/api/fridge/products", Tags: tags,
		Summary: "Add a product that is at home, or restock the one that already has this name: the quantity, or one package, is added to it. Not for what somebody ate, the diary needs no product", DefaultStatus: http.StatusCreated, Errors: []int{http.StatusConflict},
	}, func(ctx context.Context, in *createProductInput) (*productOutput, error) {
		product, err := svc.AddProduct(ctx, in.Body.ProductDraft, in.Body.origin())
		if err == nil && len(in.Body.Photos) > 0 {
			svc.KeepPhotos(ctx, product.ID, "", in.Body.Photos)
			product, err = svc.Product(ctx, product.ID) // one of them can be its picture now
		}
		return &productOutput{Body: product}, err
	})

	register(api, huma.Operation{
		OperationID: "change-product", Method: http.MethodPatch, Path: "/api/fridge/products/{id}", Tags: tags,
		Summary: "Correct a product, only with what changes: its name, quantity, package, pieces in a package, nutrition per 100 g, or anything else. The rest stays as it is",
		Errors:  []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *changeProductInput) (*productOutput, error) {
		product, err := svc.ChangeProduct(ctx, in.ID, in.Body)
		return &productOutput{Body: product}, err
	})

	register(api, huma.Operation{
		OperationID: "update-product", Method: http.MethodPut, Path: "/api/fridge/products/{id}", Tags: tags,
		Summary: "Replace all details of a product with those of a form. What is missing is gone, so use PATCH to correct something", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *updateProductInput) (*struct{}, error) {
		save := svc.UpdateProduct
		if in.Body.Scanned {
			save = svc.SaveScan
		}
		err := save(ctx, in.ID, in.Body.ProductDraft, in.Body.origin(), in.Body.PackageName)
		if err == nil {
			svc.KeepPhotos(ctx, in.ID, "", in.Body.Photos)
		}
		return nil, err
	})

	register(api, huma.Operation{
		OperationID: "set-product-stock", Method: http.MethodPatch, Path: "/api/fridge/products/{id}/stock", Tags: tags,
		Summary: "Set how much is left: have, low or out, or the exact quantity in the default_unit of the product, or both", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *stockInput) (*struct{}, error) {
		return nil, svc.SetStock(ctx, in.ID, in.Body.StockStatus, in.Body.Quantity)
	})

	register(api, huma.Operation{
		OperationID: "delete-product", Method: http.MethodDelete, Path: "/api/fridge/products/{id}", Tags: tags,
		Summary: "Delete a product; recipes keep their ingredients", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.DeleteProduct(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "list-product-photos", Method: http.MethodGet, Path: "/api/fridge/products/{id}/photos", Tags: tags,
		Summary: "All photos of a product, the oldest first", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*photosOutput, error) {
		photos, err := svc.Photos(ctx, in.ID)
		return &photosOutput{Body: photos}, err
	})

	register(api, huma.Operation{
		OperationID: "add-product-photo", Method: http.MethodPost, Path: "/api/fridge/products/{id}/photos", Tags: tags,
		Summary: "Add a photo to a product. It only becomes the main picture when there is none. The same photo is there only once", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusNotFound}, MaxBodyBytes: maxPhoto,
	}, func(ctx context.Context, in *addProductPhotoInput) (*productPhotoOutput, error) {
		photo, err := svc.AddPhoto(ctx, in.ID, in.Body.Photo)
		return &productPhotoOutput{Body: photo}, err
	})

	register(api, huma.Operation{
		OperationID: "set-main-photo", Method: http.MethodPut, Path: "/api/fridge/products/{id}/photos/{photo}/main", Tags: tags,
		Summary: "Make a photo the main picture of its product. The app does not replace it any more", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *productPhotoInput) (*struct{}, error) {
		return nil, svc.SetMainPhoto(ctx, in.ID, in.Photo)
	})

	register(api, huma.Operation{
		OperationID: "delete-product-photo", Method: http.MethodDelete, Path: "/api/fridge/products/{id}/photos/{photo}", Tags: tags,
		Summary: "Delete a photo of a product. After the main picture, the next best one takes its place", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *productPhotoInput) (*struct{}, error) {
		return nil, svc.DeletePhoto(ctx, in.ID, in.Photo)
	})
}

func registerShopping(api huma.API, svc *service.Fridge) {
	tags := []string{"Shopping"}

	register(api, huma.Operation{
		OperationID: "list-shopping", Method: http.MethodGet, Path: "/api/shopping", Tags: tags,
		Summary: "The shopping list, open items first",
	}, func(ctx context.Context, _ *struct{}) (*shoppingOutput, error) {
		list, err := svc.ShoppingList(ctx)
		return &shoppingOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "add-shopping-item", Method: http.MethodPost, Path: "/api/shopping", Tags: tags,
		Summary: "Put something on the shopping list", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *addShoppingInput) (*struct{}, error) {
		return nil, svc.AddToList(ctx, domain.ShoppingItem{
			Name: in.Body.Name, Quantity: in.Body.Quantity, StoreCategory: in.Body.StoreCategory,
		})
	})

	register(api, huma.Operation{
		OperationID: "update-shopping-item", Method: http.MethodPatch, Path: "/api/shopping/{id}", Tags: tags,
		Summary: "Check an item off (this restocks the fridge) or put it back", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *updateShoppingInput) (*struct{}, error) {
		if in.Body.IsBought {
			return nil, svc.Buy(ctx, in.ID)
		}
		return nil, svc.PutBack(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "update-shopping-items", Method: http.MethodPatch, Path: "/api/shopping", Tags: tags,
		Summary: "Check several items off at once (this restocks the fridge) or put them back", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *updateShoppingItemsInput) (*struct{}, error) {
		if in.Body.IsBought {
			return nil, svc.Buy(ctx, in.Body.IDs...)
		}
		return nil, svc.PutBack(ctx, in.Body.IDs...)
	})

	register(api, huma.Operation{
		OperationID: "delete-shopping-item", Method: http.MethodDelete, Path: "/api/shopping/{id}", Tags: tags,
		Summary: "Remove an item without buying it", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.RemoveFromList(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "clear-bought-items", Method: http.MethodPost, Path: "/api/shopping/clear-bought", Tags: tags,
		Summary: "Remove everything that is checked off", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, svc.ClearBought(ctx)
	})
}
