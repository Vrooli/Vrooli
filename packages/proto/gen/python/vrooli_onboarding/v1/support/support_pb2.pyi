import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SignInState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SIGN_IN_STATE_UNSPECIFIED: _ClassVar[SignInState]
    SIGN_IN_STATE_WAITING: _ClassVar[SignInState]
    SIGN_IN_STATE_DONE: _ClassVar[SignInState]
    SIGN_IN_STATE_REFUSED: _ClassVar[SignInState]
    SIGN_IN_STATE_EXPIRED: _ClassVar[SignInState]
SIGN_IN_STATE_UNSPECIFIED: SignInState
SIGN_IN_STATE_WAITING: SignInState
SIGN_IN_STATE_DONE: SignInState
SIGN_IN_STATE_REFUSED: SignInState
SIGN_IN_STATE_EXPIRED: SignInState

class GetAccountRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetAccountResponse(_message.Message):
    __slots__ = ("signed_in", "email", "trouble", "computer")
    SIGNED_IN_FIELD_NUMBER: _ClassVar[int]
    EMAIL_FIELD_NUMBER: _ClassVar[int]
    TROUBLE_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    signed_in: bool
    email: str
    trouble: str
    computer: _library_pb2.Computer
    def __init__(self, signed_in: _Optional[bool] = ..., email: _Optional[str] = ..., trouble: _Optional[str] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class StartSignInRequest(_message.Message):
    __slots__ = ("target", "browser_here")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    BROWSER_HERE_FIELD_NUMBER: _ClassVar[int]
    target: str
    browser_here: bool
    def __init__(self, target: _Optional[str] = ..., browser_here: _Optional[bool] = ...) -> None: ...

class StartSignInResponse(_message.Message):
    __slots__ = ("attempt_id", "sign_in_url", "code", "expires_at", "computer")
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    SIGN_IN_URL_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    attempt_id: str
    sign_in_url: str
    code: str
    expires_at: _timestamp_pb2.Timestamp
    computer: _library_pb2.Computer
    def __init__(self, attempt_id: _Optional[str] = ..., sign_in_url: _Optional[str] = ..., code: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class GetSignInRequest(_message.Message):
    __slots__ = ("target", "attempt_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    attempt_id: str
    def __init__(self, target: _Optional[str] = ..., attempt_id: _Optional[str] = ...) -> None: ...

class GetSignInResponse(_message.Message):
    __slots__ = ("state", "computer")
    STATE_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    state: SignInState
    computer: _library_pb2.Computer
    def __init__(self, state: _Optional[_Union[SignInState, str]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class SignOutRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class Amount(_message.Message):
    __slots__ = ("id", "label", "pay_url")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    PAY_URL_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    pay_url: str
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., pay_url: _Optional[str] = ...) -> None: ...

class GetSupportRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class RefreshSupportRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetSupportResponse(_message.Message):
    __slots__ = ("supporter", "through", "checked_at", "amounts", "may_invite", "signed_in", "computer")
    SUPPORTER_FIELD_NUMBER: _ClassVar[int]
    THROUGH_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    AMOUNTS_FIELD_NUMBER: _ClassVar[int]
    MAY_INVITE_FIELD_NUMBER: _ClassVar[int]
    SIGNED_IN_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    supporter: bool
    through: str
    checked_at: _timestamp_pb2.Timestamp
    amounts: _containers.RepeatedCompositeFieldContainer[Amount]
    may_invite: bool
    signed_in: bool
    computer: _library_pb2.Computer
    def __init__(self, supporter: _Optional[bool] = ..., through: _Optional[str] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., amounts: _Optional[_Iterable[_Union[Amount, _Mapping]]] = ..., may_invite: _Optional[bool] = ..., signed_in: _Optional[bool] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class SetInvitationRequest(_message.Message):
    __slots__ = ("target", "seen", "never_again")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SEEN_FIELD_NUMBER: _ClassVar[int]
    NEVER_AGAIN_FIELD_NUMBER: _ClassVar[int]
    target: str
    seen: bool
    never_again: bool
    def __init__(self, target: _Optional[str] = ..., seen: _Optional[bool] = ..., never_again: _Optional[bool] = ...) -> None: ...
