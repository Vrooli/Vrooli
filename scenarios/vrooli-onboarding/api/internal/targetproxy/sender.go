package targetproxy

import (
	"errors"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Every computer calls itself "local", so only the id tells an answer from the
// wrong computer. It is the id Vrooli Bridge gave the computer when it joined.

var (
	errTooOld        = connect.NewError(connect.CodeFailedPrecondition, errors.New("Vrooli on that computer is too old to answer here. Update it there"))
	errWrongComputer = connect.NewError(connect.CodeDataLoss, errors.New("the answer came from another computer, so it is not shown"))
)

// TooOld reports that a computer answered, but cannot say which one it is or does
// not know the question.
func TooOld(err error) bool { return errors.Is(err, errTooOld) }

// senderField is the field of an answer that names the computer it came from.
// The screens before this library have answers without one.
func senderField(answer protoreflect.MessageDescriptor) protoreflect.FieldDescriptor {
	field := answer.Fields().ByName("computer")
	if field == nil || field.Message() == nil || field.IsList() || field.Message().FullName() != (&libraryv1.Computer{}).ProtoReflect().Descriptor().FullName() {
		return nil
	}
	return field
}

// checkSender refuses an answer that did not come from the computer that was asked.
func checkSender(answer protoreflect.Message, asked string) error {
	field := senderField(answer.Descriptor())
	if field == nil {
		return nil
	}
	sender := answer.Get(field).Message()
	read := func(name protoreflect.Name) string {
		return sender.Get(sender.Descriptor().Fields().ByName(name)).String()
	}
	switch id := read("id"); {
	case !answer.Has(field) || id == "":
		return errTooOld
	case id != asked || read("target") != thisComputer:
		return errWrongComputer
	}
	return nil
}

// signAnswer writes this computer into an answer that does not name one yet, so
// that no handler can forget it.
func signAnswer(answer any, here func() *libraryv1.Computer) {
	message, ok := answer.(proto.Message)
	if !ok || here == nil {
		return
	}
	reflected := message.ProtoReflect()
	if field := senderField(reflected.Descriptor()); field != nil && !reflected.Has(field) {
		reflected.Set(field, protoreflect.ValueOfMessage(here().ProtoReflect()))
	}
}
