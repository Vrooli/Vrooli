from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PhoneAccount(_message.Message):
    __slots__ = ("id", "provider", "provider_account_id", "binding_id", "display_name", "address", "platform")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    BINDING_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    id: str
    provider: str
    provider_account_id: str
    binding_id: str
    display_name: str
    address: str
    platform: str
    def __init__(self, id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_account_id: _Optional[str] = ..., binding_id: _Optional[str] = ..., display_name: _Optional[str] = ..., address: _Optional[str] = ..., platform: _Optional[str] = ...) -> None: ...

class PhoneMessage(_message.Message):
    __slots__ = ("account_id", "message_id", "source", "sender", "received_unix_ms", "body", "ingested_unix_ms", "platform")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SENDER_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    INGESTED_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    message_id: str
    source: str
    sender: str
    received_unix_ms: int
    body: str
    ingested_unix_ms: int
    platform: str
    def __init__(self, account_id: _Optional[str] = ..., message_id: _Optional[str] = ..., source: _Optional[str] = ..., sender: _Optional[str] = ..., received_unix_ms: _Optional[int] = ..., body: _Optional[str] = ..., ingested_unix_ms: _Optional[int] = ..., platform: _Optional[str] = ...) -> None: ...

class ListPhoneAccountsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListPhoneAccountsResponse(_message.Message):
    __slots__ = ("accounts",)
    ACCOUNTS_FIELD_NUMBER: _ClassVar[int]
    accounts: _containers.RepeatedCompositeFieldContainer[PhoneAccount]
    def __init__(self, accounts: _Optional[_Iterable[_Union[PhoneAccount, _Mapping]]] = ...) -> None: ...

class RegisterPhoneAccountRequest(_message.Message):
    __slots__ = ("provider", "address", "binding_id", "display_name", "platform")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    BINDING_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    provider: str
    address: str
    binding_id: str
    display_name: str
    platform: str
    def __init__(self, provider: _Optional[str] = ..., address: _Optional[str] = ..., binding_id: _Optional[str] = ..., display_name: _Optional[str] = ..., platform: _Optional[str] = ...) -> None: ...

class RegisterPhoneAccountResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: PhoneAccount
    def __init__(self, account: _Optional[_Union[PhoneAccount, _Mapping]] = ...) -> None: ...

class ListPhoneMessagesRequest(_message.Message):
    __slots__ = ("account_id", "limit")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    limit: int
    def __init__(self, account_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListPhoneMessagesResponse(_message.Message):
    __slots__ = ("messages",)
    MESSAGES_FIELD_NUMBER: _ClassVar[int]
    messages: _containers.RepeatedCompositeFieldContainer[PhoneMessage]
    def __init__(self, messages: _Optional[_Iterable[_Union[PhoneMessage, _Mapping]]] = ...) -> None: ...

class WaitForPhoneCodeRequest(_message.Message):
    __slots__ = ("account_id", "sender_query", "purpose", "since_unix", "timeout_seconds", "exclude_code")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    SENDER_QUERY_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    SINCE_UNIX_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    EXCLUDE_CODE_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    sender_query: str
    purpose: str
    since_unix: int
    timeout_seconds: int
    exclude_code: str
    def __init__(self, account_id: _Optional[str] = ..., sender_query: _Optional[str] = ..., purpose: _Optional[str] = ..., since_unix: _Optional[int] = ..., timeout_seconds: _Optional[int] = ..., exclude_code: _Optional[str] = ...) -> None: ...

class WaitForPhoneCodeResponse(_message.Message):
    __slots__ = ("found", "account_id", "message_id", "code", "sender", "received_unix", "search_scope")
    FOUND_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    SENDER_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_UNIX_FIELD_NUMBER: _ClassVar[int]
    SEARCH_SCOPE_FIELD_NUMBER: _ClassVar[int]
    found: bool
    account_id: str
    message_id: str
    code: str
    sender: str
    received_unix: int
    search_scope: str
    def __init__(self, found: _Optional[bool] = ..., account_id: _Optional[str] = ..., message_id: _Optional[str] = ..., code: _Optional[str] = ..., sender: _Optional[str] = ..., received_unix: _Optional[int] = ..., search_scope: _Optional[str] = ...) -> None: ...

class SyncPhoneReaderRequest(_message.Message):
    __slots__ = ("account_id", "limit")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    limit: int
    def __init__(self, account_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class SyncPhoneReaderResponse(_message.Message):
    __slots__ = ("account_id", "node_id", "reader_available", "messages_read", "messages_ingested", "messages_duplicate")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    READER_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    MESSAGES_READ_FIELD_NUMBER: _ClassVar[int]
    MESSAGES_INGESTED_FIELD_NUMBER: _ClassVar[int]
    MESSAGES_DUPLICATE_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    node_id: str
    reader_available: bool
    messages_read: int
    messages_ingested: int
    messages_duplicate: int
    def __init__(self, account_id: _Optional[str] = ..., node_id: _Optional[str] = ..., reader_available: _Optional[bool] = ..., messages_read: _Optional[int] = ..., messages_ingested: _Optional[int] = ..., messages_duplicate: _Optional[int] = ...) -> None: ...

class GetSetupStatusRequest(_message.Message):
    __slots__ = ("kind", "platform")
    KIND_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    kind: str
    platform: str
    def __init__(self, kind: _Optional[str] = ..., platform: _Optional[str] = ...) -> None: ...

class SetupStep(_message.Message):
    __slots__ = ("id", "status", "detail")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    status: str
    detail: str
    def __init__(self, id: _Optional[str] = ..., status: _Optional[str] = ..., detail: _Optional[str] = ...) -> None: ...

class SetupStatus(_message.Message):
    __slots__ = ("platform", "steps", "messages_signed_in", "forwarding_enabled", "fda_granted", "last_message_at", "ready", "kind")
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    MESSAGES_SIGNED_IN_FIELD_NUMBER: _ClassVar[int]
    FORWARDING_ENABLED_FIELD_NUMBER: _ClassVar[int]
    FDA_GRANTED_FIELD_NUMBER: _ClassVar[int]
    LAST_MESSAGE_AT_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    platform: str
    steps: _containers.RepeatedCompositeFieldContainer[SetupStep]
    messages_signed_in: bool
    forwarding_enabled: bool
    fda_granted: bool
    last_message_at: int
    ready: bool
    kind: str
    def __init__(self, platform: _Optional[str] = ..., steps: _Optional[_Iterable[_Union[SetupStep, _Mapping]]] = ..., messages_signed_in: _Optional[bool] = ..., forwarding_enabled: _Optional[bool] = ..., fda_granted: _Optional[bool] = ..., last_message_at: _Optional[int] = ..., ready: _Optional[bool] = ..., kind: _Optional[str] = ...) -> None: ...
