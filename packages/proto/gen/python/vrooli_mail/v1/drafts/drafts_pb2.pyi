from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class DraftContent(_message.Message):
    __slots__ = ("sender", "to", "cc", "bcc", "subject", "text_body", "html_body", "attachment_refs", "thread_id", "in_reply_to", "references", "attachment_content_ids")
    SENDER_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    CC_FIELD_NUMBER: _ClassVar[int]
    BCC_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    TEXT_BODY_FIELD_NUMBER: _ClassVar[int]
    HTML_BODY_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_REFS_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    IN_REPLY_TO_FIELD_NUMBER: _ClassVar[int]
    REFERENCES_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_CONTENT_IDS_FIELD_NUMBER: _ClassVar[int]
    sender: str
    to: _containers.RepeatedScalarFieldContainer[str]
    cc: _containers.RepeatedScalarFieldContainer[str]
    bcc: _containers.RepeatedScalarFieldContainer[str]
    subject: str
    text_body: str
    html_body: str
    attachment_refs: _containers.RepeatedScalarFieldContainer[str]
    thread_id: str
    in_reply_to: str
    references: _containers.RepeatedScalarFieldContainer[str]
    attachment_content_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, sender: _Optional[str] = ..., to: _Optional[_Iterable[str]] = ..., cc: _Optional[_Iterable[str]] = ..., bcc: _Optional[_Iterable[str]] = ..., subject: _Optional[str] = ..., text_body: _Optional[str] = ..., html_body: _Optional[str] = ..., attachment_refs: _Optional[_Iterable[str]] = ..., thread_id: _Optional[str] = ..., in_reply_to: _Optional[str] = ..., references: _Optional[_Iterable[str]] = ..., attachment_content_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class Draft(_message.Message):
    __slots__ = ("id", "account_id", "revision", "content", "discarded", "updated_unix_ms")
    ID_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    DISCARDED_FIELD_NUMBER: _ClassVar[int]
    UPDATED_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    id: str
    account_id: str
    revision: int
    content: DraftContent
    discarded: bool
    updated_unix_ms: int
    def __init__(self, id: _Optional[str] = ..., account_id: _Optional[str] = ..., revision: _Optional[int] = ..., content: _Optional[_Union[DraftContent, _Mapping]] = ..., discarded: _Optional[bool] = ..., updated_unix_ms: _Optional[int] = ...) -> None: ...

class CreateDraftRequest(_message.Message):
    __slots__ = ("account_id", "id", "content")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    id: str
    content: DraftContent
    def __init__(self, account_id: _Optional[str] = ..., id: _Optional[str] = ..., content: _Optional[_Union[DraftContent, _Mapping]] = ...) -> None: ...

class CreateReplyDraftRequest(_message.Message):
    __slots__ = ("account_id", "id", "message_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    id: str
    message_id: str
    def __init__(self, account_id: _Optional[str] = ..., id: _Optional[str] = ..., message_id: _Optional[str] = ...) -> None: ...

class CreateForwardDraftRequest(_message.Message):
    __slots__ = ("account_id", "id", "message_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    id: str
    message_id: str
    def __init__(self, account_id: _Optional[str] = ..., id: _Optional[str] = ..., message_id: _Optional[str] = ...) -> None: ...

class GetDraftRequest(_message.Message):
    __slots__ = ("account_id", "id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    id: str
    def __init__(self, account_id: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class SaveDraftRequest(_message.Message):
    __slots__ = ("account_id", "id", "revision", "content")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    id: str
    revision: int
    content: DraftContent
    def __init__(self, account_id: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[int] = ..., content: _Optional[_Union[DraftContent, _Mapping]] = ...) -> None: ...

class AssignDraftRequest(_message.Message):
    __slots__ = ("id", "revision", "account_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    account_id: str
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., account_id: _Optional[str] = ...) -> None: ...

class SetDiscardedRequest(_message.Message):
    __slots__ = ("account_id", "id", "revision", "discarded")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    DISCARDED_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    id: str
    revision: int
    discarded: bool
    def __init__(self, account_id: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[int] = ..., discarded: _Optional[bool] = ...) -> None: ...

class DraftResponse(_message.Message):
    __slots__ = ("draft",)
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ...) -> None: ...

class DraftCursor(_message.Message):
    __slots__ = ("updated_unix_ms", "id")
    UPDATED_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    updated_unix_ms: int
    id: str
    def __init__(self, updated_unix_ms: _Optional[int] = ..., id: _Optional[str] = ...) -> None: ...

class ListDraftsRequest(_message.Message):
    __slots__ = ("account_id", "include_discarded", "page_size", "cursor")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_DISCARDED_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    include_discarded: bool
    page_size: int
    cursor: DraftCursor
    def __init__(self, account_id: _Optional[str] = ..., include_discarded: _Optional[bool] = ..., page_size: _Optional[int] = ..., cursor: _Optional[_Union[DraftCursor, _Mapping]] = ...) -> None: ...

class ListDraftsResponse(_message.Message):
    __slots__ = ("drafts", "next")
    DRAFTS_FIELD_NUMBER: _ClassVar[int]
    NEXT_FIELD_NUMBER: _ClassVar[int]
    drafts: _containers.RepeatedCompositeFieldContainer[Draft]
    next: DraftCursor
    def __init__(self, drafts: _Optional[_Iterable[_Union[Draft, _Mapping]]] = ..., next: _Optional[_Union[DraftCursor, _Mapping]] = ...) -> None: ...

class UploadAttachmentRequest(_message.Message):
    __slots__ = ("account_id", "filename", "media_type", "content")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    filename: str
    media_type: str
    content: bytes
    def __init__(self, account_id: _Optional[str] = ..., filename: _Optional[str] = ..., media_type: _Optional[str] = ..., content: _Optional[bytes] = ...) -> None: ...

class UploadAttachmentResponse(_message.Message):
    __slots__ = ("ref", "filename", "media_type", "sha256", "size_bytes")
    REF_FIELD_NUMBER: _ClassVar[int]
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    ref: str
    filename: str
    media_type: str
    sha256: str
    size_bytes: int
    def __init__(self, ref: _Optional[str] = ..., filename: _Optional[str] = ..., media_type: _Optional[str] = ..., sha256: _Optional[str] = ..., size_bytes: _Optional[int] = ...) -> None: ...

class DescribeAttachmentsRequest(_message.Message):
    __slots__ = ("account_id", "refs")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    REFS_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    refs: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, account_id: _Optional[str] = ..., refs: _Optional[_Iterable[str]] = ...) -> None: ...

class DescribeAttachmentsResponse(_message.Message):
    __slots__ = ("attachments",)
    ATTACHMENTS_FIELD_NUMBER: _ClassVar[int]
    attachments: _containers.RepeatedCompositeFieldContainer[UploadAttachmentResponse]
    def __init__(self, attachments: _Optional[_Iterable[_Union[UploadAttachmentResponse, _Mapping]]] = ...) -> None: ...
