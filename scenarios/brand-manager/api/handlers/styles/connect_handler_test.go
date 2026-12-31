package styles

import (
	"context"
	"testing"

	"brand-manager/internal/styles"
	"connectrpc.com/connect"
	stylesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles"
)

func TestMissingNameIsInputFailureBeforeStorage(t *testing.T) {
	h := NewConnectHandler(Deps{Service: styles.NewService(nil)})
	_, styleErr := h.CreateContainerStyle(context.Background(), connect.NewRequest(&stylesv1.CreateContainerStyleRequest{Name: "  "}))
	_, lineErr := h.CreateProductLine(context.Background(), connect.NewRequest(&stylesv1.CreateProductLineRequest{}))
	for _, err := range []error{styleErr, lineErr} {
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("got %v, want name validation error", err)
		}
	}
}
