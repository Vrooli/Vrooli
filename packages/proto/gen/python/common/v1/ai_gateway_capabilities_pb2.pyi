from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AIGatewayCapabilityCatalog(_message.Message):
    __slots__ = ("contract_version", "scenario", "profiles", "request_kinds", "roles", "providers")
    CONTRACT_VERSION_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PROFILES_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KINDS_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    PROVIDERS_FIELD_NUMBER: _ClassVar[int]
    contract_version: str
    scenario: str
    profiles: _containers.RepeatedCompositeFieldContainer[AIGatewayProfile]
    request_kinds: _containers.RepeatedCompositeFieldContainer[AIGatewayRequestKind]
    roles: _containers.RepeatedCompositeFieldContainer[AIGatewayRole]
    providers: _containers.RepeatedCompositeFieldContainer[AIGatewayProvider]
    def __init__(self, contract_version: _Optional[str] = ..., scenario: _Optional[str] = ..., profiles: _Optional[_Iterable[_Union[AIGatewayProfile, _Mapping]]] = ..., request_kinds: _Optional[_Iterable[_Union[AIGatewayRequestKind, _Mapping]]] = ..., roles: _Optional[_Iterable[_Union[AIGatewayRole, _Mapping]]] = ..., providers: _Optional[_Iterable[_Union[AIGatewayProvider, _Mapping]]] = ...) -> None: ...

class AIGatewayProfile(_message.Message):
    __slots__ = ("proto_name", "key", "label_key", "description_key")
    PROTO_NAME_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_KEY_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_KEY_FIELD_NUMBER: _ClassVar[int]
    proto_name: str
    key: str
    label_key: str
    description_key: str
    def __init__(self, proto_name: _Optional[str] = ..., key: _Optional[str] = ..., label_key: _Optional[str] = ..., description_key: _Optional[str] = ...) -> None: ...

class AIGatewayRequestKind(_message.Message):
    __slots__ = ("proto_name", "required_input_modalities", "output_kind", "required_provider_capabilities", "output_modality")
    PROTO_NAME_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_INPUT_MODALITIES_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_KIND_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_PROVIDER_CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_MODALITY_FIELD_NUMBER: _ClassVar[int]
    proto_name: str
    required_input_modalities: _containers.RepeatedScalarFieldContainer[str]
    output_kind: str
    required_provider_capabilities: _containers.RepeatedScalarFieldContainer[str]
    output_modality: str
    def __init__(self, proto_name: _Optional[str] = ..., required_input_modalities: _Optional[_Iterable[str]] = ..., output_kind: _Optional[str] = ..., required_provider_capabilities: _Optional[_Iterable[str]] = ..., output_modality: _Optional[str] = ...) -> None: ...

class AIGatewayRole(_message.Message):
    __slots__ = ("id", "description", "kind", "candidates", "handler_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    HANDLER_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    description: str
    kind: str
    candidates: _containers.RepeatedCompositeFieldContainer[AIGatewayRoleCandidate]
    handler_id: str
    def __init__(self, id: _Optional[str] = ..., description: _Optional[str] = ..., kind: _Optional[str] = ..., candidates: _Optional[_Iterable[_Union[AIGatewayRoleCandidate, _Mapping]]] = ..., handler_id: _Optional[str] = ...) -> None: ...

class AIGatewayRoleCandidate(_message.Message):
    __slots__ = ("provider", "resource_role", "reason")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    provider: str
    resource_role: str
    reason: str
    def __init__(self, provider: _Optional[str] = ..., resource_role: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class AIGatewayProvider(_message.Message):
    __slots__ = ("id", "supported_families", "locality", "supports_text", "spend_capable")
    ID_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FAMILIES_FIELD_NUMBER: _ClassVar[int]
    LOCALITY_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_TEXT_FIELD_NUMBER: _ClassVar[int]
    SPEND_CAPABLE_FIELD_NUMBER: _ClassVar[int]
    id: str
    supported_families: _containers.RepeatedScalarFieldContainer[str]
    locality: str
    supports_text: bool
    spend_capable: bool
    def __init__(self, id: _Optional[str] = ..., supported_families: _Optional[_Iterable[str]] = ..., locality: _Optional[str] = ..., supports_text: _Optional[bool] = ..., spend_capable: _Optional[bool] = ...) -> None: ...
