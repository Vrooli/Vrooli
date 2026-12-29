from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Account(_message.Message):
    __slots__ = ("id", "provider", "provider_account_id", "binding_id", "display_name", "address")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    BINDING_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    id: str
    provider: str
    provider_account_id: str
    binding_id: str
    display_name: str
    address: str
    def __init__(self, id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_account_id: _Optional[str] = ..., binding_id: _Optional[str] = ..., display_name: _Optional[str] = ..., address: _Optional[str] = ...) -> None: ...

class AccessSettings(_message.Message):
    __slots__ = ("revision", "allow_owner_agents_read", "allow_owner_agents_draft", "read_expires_at_unix", "draft_expires_at_unix", "allow_owner_agents_read_codes", "read_codes_expires_at_unix")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ALLOW_OWNER_AGENTS_READ_FIELD_NUMBER: _ClassVar[int]
    ALLOW_OWNER_AGENTS_DRAFT_FIELD_NUMBER: _ClassVar[int]
    READ_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    DRAFT_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    ALLOW_OWNER_AGENTS_READ_CODES_FIELD_NUMBER: _ClassVar[int]
    READ_CODES_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    revision: int
    allow_owner_agents_read: bool
    allow_owner_agents_draft: bool
    read_expires_at_unix: int
    draft_expires_at_unix: int
    allow_owner_agents_read_codes: bool
    read_codes_expires_at_unix: int
    def __init__(self, revision: _Optional[int] = ..., allow_owner_agents_read: _Optional[bool] = ..., allow_owner_agents_draft: _Optional[bool] = ..., read_expires_at_unix: _Optional[int] = ..., draft_expires_at_unix: _Optional[int] = ..., allow_owner_agents_read_codes: _Optional[bool] = ..., read_codes_expires_at_unix: _Optional[int] = ...) -> None: ...

class GetAccessSettingsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class UpdateAccessSettingsRequest(_message.Message):
    __slots__ = ("expected_revision", "allow_owner_agents_read", "allow_owner_agents_draft", "read_expires_at_unix", "draft_expires_at_unix", "allow_owner_agents_read_codes", "read_codes_expires_at_unix")
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    ALLOW_OWNER_AGENTS_READ_FIELD_NUMBER: _ClassVar[int]
    ALLOW_OWNER_AGENTS_DRAFT_FIELD_NUMBER: _ClassVar[int]
    READ_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    DRAFT_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    ALLOW_OWNER_AGENTS_READ_CODES_FIELD_NUMBER: _ClassVar[int]
    READ_CODES_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    expected_revision: int
    allow_owner_agents_read: bool
    allow_owner_agents_draft: bool
    read_expires_at_unix: int
    draft_expires_at_unix: int
    allow_owner_agents_read_codes: bool
    read_codes_expires_at_unix: int
    def __init__(self, expected_revision: _Optional[int] = ..., allow_owner_agents_read: _Optional[bool] = ..., allow_owner_agents_draft: _Optional[bool] = ..., read_expires_at_unix: _Optional[int] = ..., draft_expires_at_unix: _Optional[int] = ..., allow_owner_agents_read_codes: _Optional[bool] = ..., read_codes_expires_at_unix: _Optional[int] = ...) -> None: ...

class ListAccountsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAccountsResponse(_message.Message):
    __slots__ = ("accounts", "incomplete")
    ACCOUNTS_FIELD_NUMBER: _ClassVar[int]
    INCOMPLETE_FIELD_NUMBER: _ClassVar[int]
    accounts: _containers.RepeatedCompositeFieldContainer[Account]
    incomplete: bool
    def __init__(self, accounts: _Optional[_Iterable[_Union[Account, _Mapping]]] = ..., incomplete: _Optional[bool] = ...) -> None: ...

class GetAccountRequest(_message.Message):
    __slots__ = ("account_id",)
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    def __init__(self, account_id: _Optional[str] = ...) -> None: ...

class GetAccountResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: Account
    def __init__(self, account: _Optional[_Union[Account, _Mapping]] = ...) -> None: ...

class RegisterAccountRequest(_message.Message):
    __slots__ = ("connection_id", "read_grant_expires_at_unix")
    CONNECTION_ID_FIELD_NUMBER: _ClassVar[int]
    READ_GRANT_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    connection_id: str
    read_grant_expires_at_unix: int
    def __init__(self, connection_id: _Optional[str] = ..., read_grant_expires_at_unix: _Optional[int] = ...) -> None: ...

class RegisterAccountResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: Account
    def __init__(self, account: _Optional[_Union[Account, _Mapping]] = ...) -> None: ...

class RebindAccountRequest(_message.Message):
    __slots__ = ("account_id", "connection_id", "expected_binding_id", "read_grant_expires_at_unix")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    CONNECTION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_BINDING_ID_FIELD_NUMBER: _ClassVar[int]
    READ_GRANT_EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    connection_id: str
    expected_binding_id: str
    read_grant_expires_at_unix: int
    def __init__(self, account_id: _Optional[str] = ..., connection_id: _Optional[str] = ..., expected_binding_id: _Optional[str] = ..., read_grant_expires_at_unix: _Optional[int] = ...) -> None: ...

class RebindAccountResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: Account
    def __init__(self, account: _Optional[_Union[Account, _Mapping]] = ...) -> None: ...

class RenewReadGrantRequest(_message.Message):
    __slots__ = ("account_id", "expires_at_unix")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    expires_at_unix: int
    def __init__(self, account_id: _Optional[str] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...

class RenewReadGrantResponse(_message.Message):
    __slots__ = ("expires_at_unix",)
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    expires_at_unix: int
    def __init__(self, expires_at_unix: _Optional[int] = ...) -> None: ...

class RecoveryAccount(_message.Message):
    __slots__ = ("account_id", "binding_id", "connection_id", "address", "provider")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    BINDING_ID_FIELD_NUMBER: _ClassVar[int]
    CONNECTION_ID_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    binding_id: str
    connection_id: str
    address: str
    provider: str
    def __init__(self, account_id: _Optional[str] = ..., binding_id: _Optional[str] = ..., connection_id: _Optional[str] = ..., address: _Optional[str] = ..., provider: _Optional[str] = ...) -> None: ...

class ListRecoveryAccountsRequest(_message.Message):
    __slots__ = ("after_account_id", "limit")
    AFTER_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    after_account_id: str
    limit: int
    def __init__(self, after_account_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListRecoveryAccountsResponse(_message.Message):
    __slots__ = ("accounts", "next_account_id")
    ACCOUNTS_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    accounts: _containers.RepeatedCompositeFieldContainer[RecoveryAccount]
    next_account_id: str
    def __init__(self, accounts: _Optional[_Iterable[_Union[RecoveryAccount, _Mapping]]] = ..., next_account_id: _Optional[str] = ...) -> None: ...

class GrantBackgroundRequest(_message.Message):
    __slots__ = ("account_id", "grant_id", "allow_sync", "allow_notice", "expires_at_unix")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    ALLOW_SYNC_FIELD_NUMBER: _ClassVar[int]
    ALLOW_NOTICE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    grant_id: str
    allow_sync: bool
    allow_notice: bool
    expires_at_unix: int
    def __init__(self, account_id: _Optional[str] = ..., grant_id: _Optional[str] = ..., allow_sync: _Optional[bool] = ..., allow_notice: _Optional[bool] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...

class GrantBackgroundResponse(_message.Message):
    __slots__ = ("grant_id",)
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    grant_id: str
    def __init__(self, grant_id: _Optional[str] = ...) -> None: ...

class RevokeBackgroundRequest(_message.Message):
    __slots__ = ("account_id",)
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    def __init__(self, account_id: _Optional[str] = ...) -> None: ...

class RevokeBackgroundResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class StartSyncRequest(_message.Message):
    __slots__ = ("account_id", "mode")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    mode: str
    def __init__(self, account_id: _Optional[str] = ..., mode: _Optional[str] = ...) -> None: ...

class AdvanceSyncRequest(_message.Message):
    __slots__ = ("account_id",)
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    def __init__(self, account_id: _Optional[str] = ...) -> None: ...

class GetSyncStatusRequest(_message.Message):
    __slots__ = ("account_id",)
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    def __init__(self, account_id: _Optional[str] = ...) -> None: ...

class SyncResponse(_message.Message):
    __slots__ = ("phase", "captured_count", "updated_unix_ms", "reconciling_full_scan")
    PHASE_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_COUNT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    RECONCILING_FULL_SCAN_FIELD_NUMBER: _ClassVar[int]
    phase: str
    captured_count: int
    updated_unix_ms: int
    reconciling_full_scan: bool
    def __init__(self, phase: _Optional[str] = ..., captured_count: _Optional[int] = ..., updated_unix_ms: _Optional[int] = ..., reconciling_full_scan: _Optional[bool] = ...) -> None: ...

class GrantSendRequest(_message.Message):
    __slots__ = ("account_id", "confirmed_address", "expires_at_unix")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_ADDRESS_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    confirmed_address: str
    expires_at_unix: int
    def __init__(self, account_id: _Optional[str] = ..., confirmed_address: _Optional[str] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...

class GrantSendResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RevokeSendRequest(_message.Message):
    __slots__ = ("account_id",)
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    def __init__(self, account_id: _Optional[str] = ...) -> None: ...

class RevokeSendResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GrantDraftRequest(_message.Message):
    __slots__ = ("account_id", "expires_at_unix")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    expires_at_unix: int
    def __init__(self, account_id: _Optional[str] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...

class GrantDraftResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RevokeDraftRequest(_message.Message):
    __slots__ = ("account_id",)
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    def __init__(self, account_id: _Optional[str] = ...) -> None: ...

class RevokeDraftResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...
