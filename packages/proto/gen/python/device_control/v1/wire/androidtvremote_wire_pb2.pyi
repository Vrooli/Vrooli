from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PairingMessage(_message.Message):
    __slots__ = ("protocol_version", "status", "pairing_request", "pairing_request_ack", "pairing_option", "pairing_configuration", "pairing_configuration_ack", "pairing_secret", "pairing_secret_ack")
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PAIRING_REQUEST_FIELD_NUMBER: _ClassVar[int]
    PAIRING_REQUEST_ACK_FIELD_NUMBER: _ClassVar[int]
    PAIRING_OPTION_FIELD_NUMBER: _ClassVar[int]
    PAIRING_CONFIGURATION_FIELD_NUMBER: _ClassVar[int]
    PAIRING_CONFIGURATION_ACK_FIELD_NUMBER: _ClassVar[int]
    PAIRING_SECRET_FIELD_NUMBER: _ClassVar[int]
    PAIRING_SECRET_ACK_FIELD_NUMBER: _ClassVar[int]
    protocol_version: int
    status: int
    pairing_request: PairingRequest
    pairing_request_ack: PairingRequestAck
    pairing_option: PairingOption
    pairing_configuration: PairingConfiguration
    pairing_configuration_ack: PairingConfigurationAck
    pairing_secret: PairingSecret
    pairing_secret_ack: PairingSecretAck
    def __init__(self, protocol_version: _Optional[int] = ..., status: _Optional[int] = ..., pairing_request: _Optional[_Union[PairingRequest, _Mapping]] = ..., pairing_request_ack: _Optional[_Union[PairingRequestAck, _Mapping]] = ..., pairing_option: _Optional[_Union[PairingOption, _Mapping]] = ..., pairing_configuration: _Optional[_Union[PairingConfiguration, _Mapping]] = ..., pairing_configuration_ack: _Optional[_Union[PairingConfigurationAck, _Mapping]] = ..., pairing_secret: _Optional[_Union[PairingSecret, _Mapping]] = ..., pairing_secret_ack: _Optional[_Union[PairingSecretAck, _Mapping]] = ...) -> None: ...

class PairingRequest(_message.Message):
    __slots__ = ("package_name", "service_name")
    PACKAGE_NAME_FIELD_NUMBER: _ClassVar[int]
    SERVICE_NAME_FIELD_NUMBER: _ClassVar[int]
    package_name: str
    service_name: str
    def __init__(self, package_name: _Optional[str] = ..., service_name: _Optional[str] = ...) -> None: ...

class PairingRequestAck(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class Encoding(_message.Message):
    __slots__ = ("type", "symbol_length")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_LENGTH_FIELD_NUMBER: _ClassVar[int]
    type: int
    symbol_length: int
    def __init__(self, type: _Optional[int] = ..., symbol_length: _Optional[int] = ...) -> None: ...

class PairingOption(_message.Message):
    __slots__ = ("encoding", "input_encodings", "preferred_role")
    ENCODING_FIELD_NUMBER: _ClassVar[int]
    INPUT_ENCODINGS_FIELD_NUMBER: _ClassVar[int]
    PREFERRED_ROLE_FIELD_NUMBER: _ClassVar[int]
    encoding: Encoding
    input_encodings: _containers.RepeatedCompositeFieldContainer[Encoding]
    preferred_role: int
    def __init__(self, encoding: _Optional[_Union[Encoding, _Mapping]] = ..., input_encodings: _Optional[_Iterable[_Union[Encoding, _Mapping]]] = ..., preferred_role: _Optional[int] = ...) -> None: ...

class PairingConfiguration(_message.Message):
    __slots__ = ("encoding", "device_role")
    ENCODING_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ROLE_FIELD_NUMBER: _ClassVar[int]
    encoding: Encoding
    device_role: int
    def __init__(self, encoding: _Optional[_Union[Encoding, _Mapping]] = ..., device_role: _Optional[int] = ...) -> None: ...

class PairingConfigurationAck(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PairingSecret(_message.Message):
    __slots__ = ("secret",)
    SECRET_FIELD_NUMBER: _ClassVar[int]
    secret: bytes
    def __init__(self, secret: _Optional[bytes] = ...) -> None: ...

class PairingSecretAck(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RemoteMessage(_message.Message):
    __slots__ = ("remote_configure", "remote_set_active", "remote_error", "remote_ping_request", "remote_ping_response", "remote_key_inject", "remote_text", "remote_start", "remote_set_volume_level")
    REMOTE_CONFIGURE_FIELD_NUMBER: _ClassVar[int]
    REMOTE_SET_ACTIVE_FIELD_NUMBER: _ClassVar[int]
    REMOTE_ERROR_FIELD_NUMBER: _ClassVar[int]
    REMOTE_PING_REQUEST_FIELD_NUMBER: _ClassVar[int]
    REMOTE_PING_RESPONSE_FIELD_NUMBER: _ClassVar[int]
    REMOTE_KEY_INJECT_FIELD_NUMBER: _ClassVar[int]
    REMOTE_TEXT_FIELD_NUMBER: _ClassVar[int]
    REMOTE_START_FIELD_NUMBER: _ClassVar[int]
    REMOTE_SET_VOLUME_LEVEL_FIELD_NUMBER: _ClassVar[int]
    remote_configure: RemoteConfigure
    remote_set_active: RemoteSetActive
    remote_error: RemoteError
    remote_ping_request: RemotePingRequest
    remote_ping_response: RemotePingResponse
    remote_key_inject: RemoteKeyInject
    remote_text: RemoteText
    remote_start: RemoteStart
    remote_set_volume_level: RemoteSetVolumeLevel
    def __init__(self, remote_configure: _Optional[_Union[RemoteConfigure, _Mapping]] = ..., remote_set_active: _Optional[_Union[RemoteSetActive, _Mapping]] = ..., remote_error: _Optional[_Union[RemoteError, _Mapping]] = ..., remote_ping_request: _Optional[_Union[RemotePingRequest, _Mapping]] = ..., remote_ping_response: _Optional[_Union[RemotePingResponse, _Mapping]] = ..., remote_key_inject: _Optional[_Union[RemoteKeyInject, _Mapping]] = ..., remote_text: _Optional[_Union[RemoteText, _Mapping]] = ..., remote_start: _Optional[_Union[RemoteStart, _Mapping]] = ..., remote_set_volume_level: _Optional[_Union[RemoteSetVolumeLevel, _Mapping]] = ...) -> None: ...

class DeviceInfo(_message.Message):
    __slots__ = ("package_name", "app_name", "app_version", "system_version", "device_model", "device_version")
    PACKAGE_NAME_FIELD_NUMBER: _ClassVar[int]
    APP_NAME_FIELD_NUMBER: _ClassVar[int]
    APP_VERSION_FIELD_NUMBER: _ClassVar[int]
    SYSTEM_VERSION_FIELD_NUMBER: _ClassVar[int]
    DEVICE_MODEL_FIELD_NUMBER: _ClassVar[int]
    DEVICE_VERSION_FIELD_NUMBER: _ClassVar[int]
    package_name: str
    app_name: str
    app_version: int
    system_version: str
    device_model: str
    device_version: str
    def __init__(self, package_name: _Optional[str] = ..., app_name: _Optional[str] = ..., app_version: _Optional[int] = ..., system_version: _Optional[str] = ..., device_model: _Optional[str] = ..., device_version: _Optional[str] = ...) -> None: ...

class RemoteConfigure(_message.Message):
    __slots__ = ("active_features", "device_info")
    ACTIVE_FEATURES_FIELD_NUMBER: _ClassVar[int]
    DEVICE_INFO_FIELD_NUMBER: _ClassVar[int]
    active_features: int
    device_info: DeviceInfo
    def __init__(self, active_features: _Optional[int] = ..., device_info: _Optional[_Union[DeviceInfo, _Mapping]] = ...) -> None: ...

class RemoteSetActive(_message.Message):
    __slots__ = ("active",)
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    active: int
    def __init__(self, active: _Optional[int] = ...) -> None: ...

class RemoteStart(_message.Message):
    __slots__ = ("started",)
    STARTED_FIELD_NUMBER: _ClassVar[int]
    started: int
    def __init__(self, started: _Optional[int] = ...) -> None: ...

class RemoteError(_message.Message):
    __slots__ = ("rejected",)
    REJECTED_FIELD_NUMBER: _ClassVar[int]
    rejected: int
    def __init__(self, rejected: _Optional[int] = ...) -> None: ...

class RemotePingRequest(_message.Message):
    __slots__ = ("val1",)
    VAL1_FIELD_NUMBER: _ClassVar[int]
    val1: int
    def __init__(self, val1: _Optional[int] = ...) -> None: ...

class RemotePingResponse(_message.Message):
    __slots__ = ("val1",)
    VAL1_FIELD_NUMBER: _ClassVar[int]
    val1: int
    def __init__(self, val1: _Optional[int] = ...) -> None: ...

class RemoteKeyInject(_message.Message):
    __slots__ = ("key_code", "direction")
    KEY_CODE_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    key_code: int
    direction: int
    def __init__(self, key_code: _Optional[int] = ..., direction: _Optional[int] = ...) -> None: ...

class RemoteText(_message.Message):
    __slots__ = ("unknown_1", "unknown_2", "field")
    UNKNOWN_1_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_2_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    unknown_1: int
    unknown_2: int
    field: RemoteTextField
    def __init__(self, unknown_1: _Optional[int] = ..., unknown_2: _Optional[int] = ..., field: _Optional[_Union[RemoteTextField, _Mapping]] = ...) -> None: ...

class RemoteTextField(_message.Message):
    __slots__ = ("unknown_1", "value")
    UNKNOWN_1_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    unknown_1: int
    value: RemoteTextFieldValue
    def __init__(self, unknown_1: _Optional[int] = ..., value: _Optional[_Union[RemoteTextFieldValue, _Mapping]] = ...) -> None: ...

class RemoteTextFieldValue(_message.Message):
    __slots__ = ("unknown_1", "unknown_2", "text")
    UNKNOWN_1_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_2_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    unknown_1: int
    unknown_2: int
    text: str
    def __init__(self, unknown_1: _Optional[int] = ..., unknown_2: _Optional[int] = ..., text: _Optional[str] = ...) -> None: ...

class RemoteSetVolumeLevel(_message.Message):
    __slots__ = ("native_max", "native_level", "ext_flag", "amp_max", "amp_level", "muted")
    NATIVE_MAX_FIELD_NUMBER: _ClassVar[int]
    NATIVE_LEVEL_FIELD_NUMBER: _ClassVar[int]
    EXT_FLAG_FIELD_NUMBER: _ClassVar[int]
    AMP_MAX_FIELD_NUMBER: _ClassVar[int]
    AMP_LEVEL_FIELD_NUMBER: _ClassVar[int]
    MUTED_FIELD_NUMBER: _ClassVar[int]
    native_max: int
    native_level: int
    ext_flag: int
    amp_max: int
    amp_level: int
    muted: int
    def __init__(self, native_max: _Optional[int] = ..., native_level: _Optional[int] = ..., ext_flag: _Optional[int] = ..., amp_max: _Optional[int] = ..., amp_level: _Optional[int] = ..., muted: _Optional[int] = ...) -> None: ...
