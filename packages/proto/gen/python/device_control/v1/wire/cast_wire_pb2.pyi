from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CastMessage(_message.Message):
    __slots__ = ("protocol_version", "source_id", "destination_id", "namespace", "payload_type", "payload_utf8", "payload_binary")
    class PayloadType(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        STRING: _ClassVar[CastMessage.PayloadType]
        BINARY: _ClassVar[CastMessage.PayloadType]
    STRING: CastMessage.PayloadType
    BINARY: CastMessage.PayloadType
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    NAMESPACE_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_TYPE_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_UTF8_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_BINARY_FIELD_NUMBER: _ClassVar[int]
    protocol_version: int
    source_id: str
    destination_id: str
    namespace: str
    payload_type: CastMessage.PayloadType
    payload_utf8: str
    payload_binary: bytes
    def __init__(self, protocol_version: _Optional[int] = ..., source_id: _Optional[str] = ..., destination_id: _Optional[str] = ..., namespace: _Optional[str] = ..., payload_type: _Optional[_Union[CastMessage.PayloadType, str]] = ..., payload_utf8: _Optional[str] = ..., payload_binary: _Optional[bytes] = ...) -> None: ...

class DeviceAuthMessage(_message.Message):
    __slots__ = ("challenge", "response")
    class Challenge(_message.Message):
        __slots__ = ("sender_nonce", "hash_algorithm")
        SENDER_NONCE_FIELD_NUMBER: _ClassVar[int]
        HASH_ALGORITHM_FIELD_NUMBER: _ClassVar[int]
        sender_nonce: bytes
        hash_algorithm: int
        def __init__(self, sender_nonce: _Optional[bytes] = ..., hash_algorithm: _Optional[int] = ...) -> None: ...
    class AuthResponse(_message.Message):
        __slots__ = ("signature", "certificate", "hash_algorithm", "sender_nonce", "signature_algorithm")
        SIGNATURE_FIELD_NUMBER: _ClassVar[int]
        CERTIFICATE_FIELD_NUMBER: _ClassVar[int]
        HASH_ALGORITHM_FIELD_NUMBER: _ClassVar[int]
        SENDER_NONCE_FIELD_NUMBER: _ClassVar[int]
        SIGNATURE_ALGORITHM_FIELD_NUMBER: _ClassVar[int]
        signature: bytes
        certificate: bytes
        hash_algorithm: int
        sender_nonce: bytes
        signature_algorithm: int
        def __init__(self, signature: _Optional[bytes] = ..., certificate: _Optional[bytes] = ..., hash_algorithm: _Optional[int] = ..., sender_nonce: _Optional[bytes] = ..., signature_algorithm: _Optional[int] = ...) -> None: ...
    CHALLENGE_FIELD_NUMBER: _ClassVar[int]
    RESPONSE_FIELD_NUMBER: _ClassVar[int]
    challenge: DeviceAuthMessage.Challenge
    response: DeviceAuthMessage.AuthResponse
    def __init__(self, challenge: _Optional[_Union[DeviceAuthMessage.Challenge, _Mapping]] = ..., response: _Optional[_Union[DeviceAuthMessage.AuthResponse, _Mapping]] = ...) -> None: ...
