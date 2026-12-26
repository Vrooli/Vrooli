package ops

import (
	"reflect"
	"testing"

	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/reflect/protoreflect"

	"image-tools/internal/capability"
)

// Every scalar field is given a distinctive value, so a bound field must come
// out non-zero on the compute struct. The count of non-zero struct fields must
// therefore equal the count of message fields.
func TestEveryWireParameterIsBound(t *testing.T) {
	oneof := (&opsv1.OpParams{}).ProtoReflect().Descriptor().Oneofs().ByName("op")
	if oneof == nil {
		t.Fatal("OpParams has no op oneof")
	}
	for i := 0; i < oneof.Fields().Len(); i++ {
		member := oneof.Fields().Get(i)
		op := string(member.Name())
		if m, _ := capability.Get(op); m.Layered {
			continue
		}
		pb := &opsv1.OpParams{}
		target := pb.ProtoReflect().Mutable(member).Message()
		sub := member.Message()
		for j := 0; j < sub.Fields().Len(); j++ {
			setDistinctive(target, sub.Fields().Get(j))
		}
		p, err := FromProto(op, pb)
		if err != nil {
			t.Errorf("%s: Translate: %v", op, err)
			continue
		}
		if got, want := nonZeroFields(p), sub.Fields().Len(); got != want {
			t.Errorf("%s: %d of %d parameters reached the engine: %s", op, got, want, describe(p))
		}
	}
}

func nonZeroFields(p *Settings) int {
	v := reflect.ValueOf(p).Elem()
	count := 0
	for i := 0; i < v.NumField(); i++ {
		if !v.Field(i).IsZero() {
			count++
		}
	}
	return count
}

func describe(p *Settings) string {
	v := reflect.ValueOf(p).Elem()
	set := make([]string, 0, v.NumField())
	for i := 0; i < v.NumField(); i++ {
		if !v.Field(i).IsZero() {
			set = append(set, v.Type().Field(i).Name)
		}
	}
	return "bound " + join(set)
}

func join(v []string) string {
	out := ""
	for i, s := range v {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

func setDistinctive(msg protoreflect.Message, fd protoreflect.FieldDescriptor) {
	switch {
	case fd.IsList():
		switch fd.Kind() {
		case protoreflect.StringKind:
			msg.Mutable(fd).List().Append(protoreflect.ValueOfString("wire-bound-sentinel"))
		case protoreflect.Int32Kind:
			msg.Mutable(fd).List().Append(protoreflect.ValueOfInt32(7))
		}
	case fd.Kind() == protoreflect.StringKind:
		msg.Set(fd, protoreflect.ValueOfString("wire-bound-sentinel"))
	case fd.Kind() == protoreflect.BoolKind:
		msg.Set(fd, protoreflect.ValueOfBool(true))
	case fd.Kind() == protoreflect.DoubleKind, fd.Kind() == protoreflect.FloatKind:
		msg.Set(fd, protoreflect.ValueOfFloat64(0.5))
	default:
		msg.Set(fd, protoreflect.ValueOfInt64(3))
	}
}
