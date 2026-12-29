from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class Payer(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PAYER_UNSPECIFIED: _ClassVar[Payer]
    PAYER_OWN_ACCOUNT: _ClassVar[Payer]
    PAYER_VROOLI_CREDIT: _ClassVar[Payer]

class Basis(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    BASIS_UNSPECIFIED: _ClassVar[Basis]
    BASIS_OUR_COUNT: _ClassVar[Basis]
    BASIS_PROVIDER_USAGE: _ClassVar[Basis]
    BASIS_INVOICE: _ClassVar[Basis]
PAYER_UNSPECIFIED: Payer
PAYER_OWN_ACCOUNT: Payer
PAYER_VROOLI_CREDIT: Payer
BASIS_UNSPECIFIED: Basis
BASIS_OUR_COUNT: Basis
BASIS_PROVIDER_USAGE: Basis
BASIS_INVOICE: Basis

class Money(_message.Message):
    __slots__ = ("currency", "micros")
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    MICROS_FIELD_NUMBER: _ClassVar[int]
    currency: str
    micros: int
    def __init__(self, currency: _Optional[str] = ..., micros: _Optional[int] = ...) -> None: ...
