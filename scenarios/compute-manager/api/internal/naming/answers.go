package naming

import (
	"context"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Answers names every offer and region in what a service answers, in the
// caller's language. The engine and the records keep the provider's own words,
// and an offer's size and region stay as the provider wrote them.
func Answers() connect.Option {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			response, err := next(ctx, request)
			if err != nil || response == nil {
				return response, err
			}
			if message, ok := response.Any().(proto.Message); ok {
				Name(LanguageOf(request.Header().Get("Accept-Language")), message)
			}
			return response, nil
		}
	}))
}

// Name writes the names into one message and everything it holds.
func Name(l Language, message proto.Message) { l.walk(message.ProtoReflect()) }

func (l Language) walk(message protoreflect.Message) {
	switch found := message.Interface().(type) {
	case *rentalv1.Offer:
		l.Offer(found)
		return
	case *rentalv1.Receipt:
		l.Receipt(found)
		return
	case *accountsv1.Region:
		found.Name = l.Place(found.GetId(), found.GetName())
		return
	}
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.IsMap():
		case field.Message() == nil:
		case field.IsList():
			for i := range value.List().Len() {
				l.walk(value.List().Get(i).Message())
			}
		default:
			l.walk(value.Message())
		}
		return true
	})
}

// Receipt names a computer in the reader's language, if it still has the name
// its size gave it. A name somebody chose stays.
func (l Language) Receipt(r *rentalv1.Receipt) {
	h := r.GetHardware()
	m := Machine{Cores: h.GetCores(), MemoryBytes: h.GetMemoryBytes(), GPUName: h.GetGpuName(), GPUMemoryBytes: h.GetGpuMemoryBytes()}
	name, number := r.GetComputerName(), ""
	if before, last, found := cutLast(name, " "); found && !Given(name, m) {
		if _, err := strconv.Atoi(last); err == nil {
			name, number = before, " "+last
		}
	}
	if Given(name, m) {
		r.ComputerName = l.Hardware(m) + number
	}
}

func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// Offer names one offer. Without cores or memory it keeps the provider's name.
func (l Language) Offer(o *rentalv1.Offer) {
	h := o.GetHardware()
	if name := l.Hardware(Machine{Cores: h.GetCores(), MemoryBytes: h.GetMemoryBytes(), GPUName: h.GetGpuName(), GPUMemoryBytes: h.GetGpuMemoryBytes()}); name != "" {
		o.Name = name
	}
	o.RegionName = l.Place(o.GetRegion(), o.GetRegionName())
}
