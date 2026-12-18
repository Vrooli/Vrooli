from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ReviewFile(_message.Message):
    __slots__ = ("name", "ref", "sha256", "content", "media_type")
    NAME_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    name: str
    ref: str
    sha256: str
    content: bytes
    media_type: str
    def __init__(self, name: _Optional[str] = ..., ref: _Optional[str] = ..., sha256: _Optional[str] = ..., content: _Optional[bytes] = ..., media_type: _Optional[str] = ...) -> None: ...

class RequestReviewRequest(_message.Message):
    __slots__ = ("account_id", "draft_id", "draft_revision", "proposal_id", "question", "why", "verification_status", "verification_details", "verification_checked_at_unix", "follow_up_owner", "on_reply", "on_silence", "deadline_unix", "review_files", "notify_account_owner", "follow_up_agent_run_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    WHY_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_DETAILS_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_CHECKED_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    FOLLOW_UP_OWNER_FIELD_NUMBER: _ClassVar[int]
    ON_REPLY_FIELD_NUMBER: _ClassVar[int]
    ON_SILENCE_FIELD_NUMBER: _ClassVar[int]
    DEADLINE_UNIX_FIELD_NUMBER: _ClassVar[int]
    REVIEW_FILES_FIELD_NUMBER: _ClassVar[int]
    NOTIFY_ACCOUNT_OWNER_FIELD_NUMBER: _ClassVar[int]
    FOLLOW_UP_AGENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    draft_id: str
    draft_revision: int
    proposal_id: str
    question: str
    why: str
    verification_status: str
    verification_details: str
    verification_checked_at_unix: int
    follow_up_owner: str
    on_reply: str
    on_silence: str
    deadline_unix: int
    review_files: _containers.RepeatedCompositeFieldContainer[ReviewFile]
    notify_account_owner: bool
    follow_up_agent_run_id: str
    def __init__(self, account_id: _Optional[str] = ..., draft_id: _Optional[str] = ..., draft_revision: _Optional[int] = ..., proposal_id: _Optional[str] = ..., question: _Optional[str] = ..., why: _Optional[str] = ..., verification_status: _Optional[str] = ..., verification_details: _Optional[str] = ..., verification_checked_at_unix: _Optional[int] = ..., follow_up_owner: _Optional[str] = ..., on_reply: _Optional[str] = ..., on_silence: _Optional[str] = ..., deadline_unix: _Optional[int] = ..., review_files: _Optional[_Iterable[_Union[ReviewFile, _Mapping]]] = ..., notify_account_owner: _Optional[bool] = ..., follow_up_agent_run_id: _Optional[str] = ...) -> None: ...

class RequestReviewResponse(_message.Message):
    __slots__ = ("ask_id", "usable")
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    USABLE_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    usable: bool
    def __init__(self, ask_id: _Optional[str] = ..., usable: _Optional[bool] = ...) -> None: ...

class ReconcileReviewRequest(_message.Message):
    __slots__ = ("account_id", "proposal_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    proposal_id: str
    def __init__(self, account_id: _Optional[str] = ..., proposal_id: _Optional[str] = ...) -> None: ...

class ReconcileSendRequest(_message.Message):
    __slots__ = ("account_id", "command_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    command_id: str
    def __init__(self, account_id: _Optional[str] = ..., command_id: _Optional[str] = ...) -> None: ...

class ReconcileSendResponse(_message.Message):
    __slots__ = ("provider_message_id", "provider_thread_id")
    PROVIDER_MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    provider_message_id: str
    provider_thread_id: str
    def __init__(self, provider_message_id: _Optional[str] = ..., provider_thread_id: _Optional[str] = ...) -> None: ...

class SendApprovedRequest(_message.Message):
    __slots__ = ("account_id", "proposal_id", "command_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    proposal_id: str
    command_id: str
    def __init__(self, account_id: _Optional[str] = ..., proposal_id: _Optional[str] = ..., command_id: _Optional[str] = ...) -> None: ...

class SendApprovedResponse(_message.Message):
    __slots__ = ("provider_message_id", "provider_thread_id")
    PROVIDER_MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    provider_message_id: str
    provider_thread_id: str
    def __init__(self, provider_message_id: _Optional[str] = ..., provider_thread_id: _Optional[str] = ...) -> None: ...

class GetFollowUpRequest(_message.Message):
    __slots__ = ("account_id", "command_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    command_id: str
    def __init__(self, account_id: _Optional[str] = ..., command_id: _Optional[str] = ...) -> None: ...

class GetFollowUpResponse(_message.Message):
    __slots__ = ("proposal_id", "provider_message_id", "provider_thread_id", "owner", "on_reply", "on_silence", "internet_message_id", "follow_up_agent_run_id")
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    ON_REPLY_FIELD_NUMBER: _ClassVar[int]
    ON_SILENCE_FIELD_NUMBER: _ClassVar[int]
    INTERNET_MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    FOLLOW_UP_AGENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    proposal_id: str
    provider_message_id: str
    provider_thread_id: str
    owner: str
    on_reply: str
    on_silence: str
    internet_message_id: str
    follow_up_agent_run_id: str
    def __init__(self, proposal_id: _Optional[str] = ..., provider_message_id: _Optional[str] = ..., provider_thread_id: _Optional[str] = ..., owner: _Optional[str] = ..., on_reply: _Optional[str] = ..., on_silence: _Optional[str] = ..., internet_message_id: _Optional[str] = ..., follow_up_agent_run_id: _Optional[str] = ...) -> None: ...

class ListFollowUpsRequest(_message.Message):
    __slots__ = ("account_id", "limit", "after_command_id", "assigned_to_me")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    AFTER_COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    ASSIGNED_TO_ME_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    limit: int
    after_command_id: str
    assigned_to_me: bool
    def __init__(self, account_id: _Optional[str] = ..., limit: _Optional[int] = ..., after_command_id: _Optional[str] = ..., assigned_to_me: _Optional[bool] = ...) -> None: ...

class FollowUpEntry(_message.Message):
    __slots__ = ("command_id", "follow_up", "possible_reply_count", "reply_evidence_available")
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    FOLLOW_UP_FIELD_NUMBER: _ClassVar[int]
    POSSIBLE_REPLY_COUNT_FIELD_NUMBER: _ClassVar[int]
    REPLY_EVIDENCE_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    command_id: str
    follow_up: GetFollowUpResponse
    possible_reply_count: int
    reply_evidence_available: bool
    def __init__(self, command_id: _Optional[str] = ..., follow_up: _Optional[_Union[GetFollowUpResponse, _Mapping]] = ..., possible_reply_count: _Optional[int] = ..., reply_evidence_available: _Optional[bool] = ...) -> None: ...

class ListFollowUpsResponse(_message.Message):
    __slots__ = ("entries", "next_command_id")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    NEXT_COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[FollowUpEntry]
    next_command_id: str
    def __init__(self, entries: _Optional[_Iterable[_Union[FollowUpEntry, _Mapping]]] = ..., next_command_id: _Optional[str] = ...) -> None: ...

class CreateReplyWaitRequest(_message.Message):
    __slots__ = ("account_id", "command_id", "request_id", "expires_at_unix")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    command_id: str
    request_id: str
    expires_at_unix: int
    def __init__(self, account_id: _Optional[str] = ..., command_id: _Optional[str] = ..., request_id: _Optional[str] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...

class CreateReplyWaitResponse(_message.Message):
    __slots__ = ("handle", "expires_at_unix")
    HANDLE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    handle: str
    expires_at_unix: int
    def __init__(self, handle: _Optional[str] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...

class GetReplyWaitRequest(_message.Message):
    __slots__ = ("handle",)
    HANDLE_FIELD_NUMBER: _ClassVar[int]
    handle: str
    def __init__(self, handle: _Optional[str] = ...) -> None: ...

class GetReplyWaitForRunRequest(_message.Message):
    __slots__ = ("handle", "run_id")
    HANDLE_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    handle: str
    run_id: str
    def __init__(self, handle: _Optional[str] = ..., run_id: _Optional[str] = ...) -> None: ...

class GetReplyWaitResponse(_message.Message):
    __slots__ = ("possible_reply_count", "expires_at_unix")
    POSSIBLE_REPLY_COUNT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    possible_reply_count: int
    expires_at_unix: int
    def __init__(self, possible_reply_count: _Optional[int] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...
