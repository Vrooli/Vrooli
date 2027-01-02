import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class WatchState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WATCH_STATE_UNSPECIFIED: _ClassVar[WatchState]
    WATCH_STATE_NONE: _ClassVar[WatchState]
    WATCH_STATE_INSTALLING: _ClassVar[WatchState]
    WATCH_STATE_WATCHING: _ClassVar[WatchState]
    WATCH_STATE_QUIET: _ClassVar[WatchState]
    WATCH_STATE_CLOCK_WRONG: _ClassVar[WatchState]
    WATCH_STATE_KEY_REFUSED: _ClassVar[WatchState]
WATCH_STATE_UNSPECIFIED: WatchState
WATCH_STATE_NONE: WatchState
WATCH_STATE_INSTALLING: WatchState
WATCH_STATE_WATCHING: WatchState
WATCH_STATE_QUIET: WatchState
WATCH_STATE_CLOCK_WRONG: WatchState
WATCH_STATE_KEY_REFUSED: WatchState

class ProviderKey(_message.Message):
    __slots__ = ("provider_id", "provider_name", "scope", "ready", "reason")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    provider_name: str
    scope: str
    ready: bool
    reason: str
    def __init__(self, provider_id: _Optional[str] = ..., provider_name: _Optional[str] = ..., scope: _Optional[str] = ..., ready: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class Watcher(_message.Message):
    __slots__ = ("state", "computer_id", "computer_name", "last_heard_at", "sent_version", "confirmed_version", "keys", "reason", "next", "leaving")
    STATE_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_NAME_FIELD_NUMBER: _ClassVar[int]
    LAST_HEARD_AT_FIELD_NUMBER: _ClassVar[int]
    SENT_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_VERSION_FIELD_NUMBER: _ClassVar[int]
    KEYS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    NEXT_FIELD_NUMBER: _ClassVar[int]
    LEAVING_FIELD_NUMBER: _ClassVar[int]
    state: WatchState
    computer_id: str
    computer_name: str
    last_heard_at: _timestamp_pb2.Timestamp
    sent_version: int
    confirmed_version: int
    keys: _containers.RepeatedCompositeFieldContainer[ProviderKey]
    reason: str
    next: Watcher
    leaving: _containers.RepeatedCompositeFieldContainer[Watcher]
    def __init__(self, state: _Optional[_Union[WatchState, str]] = ..., computer_id: _Optional[str] = ..., computer_name: _Optional[str] = ..., last_heard_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., sent_version: _Optional[int] = ..., confirmed_version: _Optional[int] = ..., keys: _Optional[_Iterable[_Union[ProviderKey, _Mapping]]] = ..., reason: _Optional[str] = ..., next: _Optional[_Union[Watcher, _Mapping]] = ..., leaving: _Optional[_Iterable[_Union[Watcher, _Mapping]]] = ...) -> None: ...

class Candidate(_message.Message):
    __slots__ = ("computer_id", "name", "kind", "suggested", "usable", "reason", "keys", "will_start_without_sign_in")
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_FIELD_NUMBER: _ClassVar[int]
    USABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    KEYS_FIELD_NUMBER: _ClassVar[int]
    WILL_START_WITHOUT_SIGN_IN_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    name: str
    kind: str
    suggested: bool
    usable: bool
    reason: str
    keys: _containers.RepeatedCompositeFieldContainer[ProviderKey]
    will_start_without_sign_in: bool
    def __init__(self, computer_id: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[str] = ..., suggested: _Optional[bool] = ..., usable: _Optional[bool] = ..., reason: _Optional[str] = ..., keys: _Optional[_Iterable[_Union[ProviderKey, _Mapping]]] = ..., will_start_without_sign_in: _Optional[bool] = ...) -> None: ...

class GetWatcherRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetWatcherResponse(_message.Message):
    __slots__ = ("watcher",)
    WATCHER_FIELD_NUMBER: _ClassVar[int]
    watcher: Watcher
    def __init__(self, watcher: _Optional[_Union[Watcher, _Mapping]] = ...) -> None: ...

class ListCandidatesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListCandidatesResponse(_message.Message):
    __slots__ = ("candidates",)
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    candidates: _containers.RepeatedCompositeFieldContainer[Candidate]
    def __init__(self, candidates: _Optional[_Iterable[_Union[Candidate, _Mapping]]] = ...) -> None: ...

class ChooseWatcherRequest(_message.Message):
    __slots__ = ("computer_id",)
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    def __init__(self, computer_id: _Optional[str] = ...) -> None: ...

class ChooseWatcherResponse(_message.Message):
    __slots__ = ("watcher",)
    WATCHER_FIELD_NUMBER: _ClassVar[int]
    watcher: Watcher
    def __init__(self, watcher: _Optional[_Union[Watcher, _Mapping]] = ...) -> None: ...

class Resource(_message.Message):
    __slots__ = ("kind", "id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class WatchEntry(_message.Message):
    __slots__ = ("rental_id", "provider_id", "mark", "resources", "end_at", "account")
    RENTAL_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    MARK_FIELD_NUMBER: _ClassVar[int]
    RESOURCES_FIELD_NUMBER: _ClassVar[int]
    END_AT_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    rental_id: str
    provider_id: str
    mark: str
    resources: _containers.RepeatedCompositeFieldContainer[Resource]
    end_at: _timestamp_pb2.Timestamp
    account: str
    def __init__(self, rental_id: _Optional[str] = ..., provider_id: _Optional[str] = ..., mark: _Optional[str] = ..., resources: _Optional[_Iterable[_Union[Resource, _Mapping]]] = ..., end_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., account: _Optional[str] = ...) -> None: ...

class WatchList(_message.Message):
    __slots__ = ("sender_id", "version", "entries", "sent_at", "taken_result_ids", "provider_ids", "rehearsal_provider_ids")
    SENDER_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    SENT_AT_FIELD_NUMBER: _ClassVar[int]
    TAKEN_RESULT_IDS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_IDS_FIELD_NUMBER: _ClassVar[int]
    REHEARSAL_PROVIDER_IDS_FIELD_NUMBER: _ClassVar[int]
    sender_id: str
    version: int
    entries: _containers.RepeatedCompositeFieldContainer[WatchEntry]
    sent_at: _timestamp_pb2.Timestamp
    taken_result_ids: _containers.RepeatedScalarFieldContainer[str]
    provider_ids: _containers.RepeatedScalarFieldContainer[str]
    rehearsal_provider_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, sender_id: _Optional[str] = ..., version: _Optional[int] = ..., entries: _Optional[_Iterable[_Union[WatchEntry, _Mapping]]] = ..., sent_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., taken_result_ids: _Optional[_Iterable[str]] = ..., provider_ids: _Optional[_Iterable[str]] = ..., rehearsal_provider_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class WatchResult(_message.Message):
    __slots__ = ("id", "rental_id", "provider_id", "outcome", "resources", "tried_at", "tries", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    RENTAL_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    RESOURCES_FIELD_NUMBER: _ClassVar[int]
    TRIED_AT_FIELD_NUMBER: _ClassVar[int]
    TRIES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    rental_id: str
    provider_id: str
    outcome: str
    resources: _containers.RepeatedCompositeFieldContainer[ResourceResult]
    tried_at: _timestamp_pb2.Timestamp
    tries: int
    reason: str
    def __init__(self, id: _Optional[str] = ..., rental_id: _Optional[str] = ..., provider_id: _Optional[str] = ..., outcome: _Optional[str] = ..., resources: _Optional[_Iterable[_Union[ResourceResult, _Mapping]]] = ..., tried_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., tries: _Optional[int] = ..., reason: _Optional[str] = ...) -> None: ...

class ResourceResult(_message.Message):
    __slots__ = ("resource", "confirmed_gone_at")
    RESOURCE_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_GONE_AT_FIELD_NUMBER: _ClassVar[int]
    resource: Resource
    confirmed_gone_at: _timestamp_pb2.Timestamp
    def __init__(self, resource: _Optional[_Union[Resource, _Mapping]] = ..., confirmed_gone_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class WatchReport(_message.Message):
    __slots__ = ("confirmed_version", "now", "last_check_at", "results", "keys", "clock_ahead_seconds", "refused", "rehearsal_provider_ids")
    CONFIRMED_VERSION_FIELD_NUMBER: _ClassVar[int]
    NOW_FIELD_NUMBER: _ClassVar[int]
    LAST_CHECK_AT_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    KEYS_FIELD_NUMBER: _ClassVar[int]
    CLOCK_AHEAD_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REFUSED_FIELD_NUMBER: _ClassVar[int]
    REHEARSAL_PROVIDER_IDS_FIELD_NUMBER: _ClassVar[int]
    confirmed_version: int
    now: _timestamp_pb2.Timestamp
    last_check_at: _timestamp_pb2.Timestamp
    results: _containers.RepeatedCompositeFieldContainer[WatchResult]
    keys: _containers.RepeatedCompositeFieldContainer[ProviderKey]
    clock_ahead_seconds: int
    refused: str
    rehearsal_provider_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, confirmed_version: _Optional[int] = ..., now: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_check_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., results: _Optional[_Iterable[_Union[WatchResult, _Mapping]]] = ..., keys: _Optional[_Iterable[_Union[ProviderKey, _Mapping]]] = ..., clock_ahead_seconds: _Optional[int] = ..., refused: _Optional[str] = ..., rehearsal_provider_ids: _Optional[_Iterable[str]] = ...) -> None: ...
