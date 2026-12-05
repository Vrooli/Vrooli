import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Basis(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    BASIS_UNSPECIFIED: _ClassVar[Basis]
    BASIS_AUTHORITATIVE: _ClassVar[Basis]
    BASIS_DERIVED: _ClassVar[Basis]
    BASIS_OPERATOR_ASSERTED: _ClassVar[Basis]
    BASIS_PROJECTED: _ClassVar[Basis]

class CreditLotRail(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CREDIT_LOT_RAIL_UNSPECIFIED: _ClassVar[CreditLotRail]
    CREDIT_LOT_RAIL_STRIPE: _ClassVar[CreditLotRail]
    CREDIT_LOT_RAIL_CRYPTO: _ClassVar[CreditLotRail]

class CreditLotRecourse(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CREDIT_LOT_RECOURSE_UNSPECIFIED: _ClassVar[CreditLotRecourse]
    CREDIT_LOT_RECOURSE_CHARGEBACK: _ClassVar[CreditLotRecourse]
    CREDIT_LOT_RECOURSE_NO_CHARGEBACK: _ClassVar[CreditLotRecourse]
BASIS_UNSPECIFIED: Basis
BASIS_AUTHORITATIVE: Basis
BASIS_DERIVED: Basis
BASIS_OPERATOR_ASSERTED: Basis
BASIS_PROJECTED: Basis
CREDIT_LOT_RAIL_UNSPECIFIED: CreditLotRail
CREDIT_LOT_RAIL_STRIPE: CreditLotRail
CREDIT_LOT_RAIL_CRYPTO: CreditLotRail
CREDIT_LOT_RECOURSE_UNSPECIFIED: CreditLotRecourse
CREDIT_LOT_RECOURSE_CHARGEBACK: CreditLotRecourse
CREDIT_LOT_RECOURSE_NO_CHARGEBACK: CreditLotRecourse

class CreditLotTransition(_message.Message):
    __slots__ = ("credit_lot_id", "credit_lot_owner", "rail", "recourse", "kind", "origin_payment_id", "source_event_id", "source_event_type", "atomic_delta", "asset_id", "decimals", "transition_id", "livemode")
    class Kind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        KIND_UNSPECIFIED: _ClassVar[CreditLotTransition.Kind]
        KIND_ORIGIN: _ClassVar[CreditLotTransition.Kind]
        KIND_REFUND: _ClassVar[CreditLotTransition.Kind]
        KIND_DISPUTE: _ClassVar[CreditLotTransition.Kind]
        KIND_DISPUTE_SETTLEMENT: _ClassVar[CreditLotTransition.Kind]
        KIND_FEE: _ClassVar[CreditLotTransition.Kind]
        KIND_CORRECTION: _ClassVar[CreditLotTransition.Kind]
        KIND_HOLD: _ClassVar[CreditLotTransition.Kind]
        KIND_HOLD_RELEASE: _ClassVar[CreditLotTransition.Kind]
        KIND_SPEND_ALLOCATION: _ClassVar[CreditLotTransition.Kind]
    KIND_UNSPECIFIED: CreditLotTransition.Kind
    KIND_ORIGIN: CreditLotTransition.Kind
    KIND_REFUND: CreditLotTransition.Kind
    KIND_DISPUTE: CreditLotTransition.Kind
    KIND_DISPUTE_SETTLEMENT: CreditLotTransition.Kind
    KIND_FEE: CreditLotTransition.Kind
    KIND_CORRECTION: CreditLotTransition.Kind
    KIND_HOLD: CreditLotTransition.Kind
    KIND_HOLD_RELEASE: CreditLotTransition.Kind
    KIND_SPEND_ALLOCATION: CreditLotTransition.Kind
    CREDIT_LOT_ID_FIELD_NUMBER: _ClassVar[int]
    CREDIT_LOT_OWNER_FIELD_NUMBER: _ClassVar[int]
    RAIL_FIELD_NUMBER: _ClassVar[int]
    RECOURSE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_PAYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_EVENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    ATOMIC_DELTA_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    DECIMALS_FIELD_NUMBER: _ClassVar[int]
    TRANSITION_ID_FIELD_NUMBER: _ClassVar[int]
    LIVEMODE_FIELD_NUMBER: _ClassVar[int]
    credit_lot_id: str
    credit_lot_owner: str
    rail: CreditLotRail
    recourse: CreditLotRecourse
    kind: CreditLotTransition.Kind
    origin_payment_id: str
    source_event_id: str
    source_event_type: str
    atomic_delta: str
    asset_id: str
    decimals: int
    transition_id: str
    livemode: bool
    def __init__(self, credit_lot_id: _Optional[str] = ..., credit_lot_owner: _Optional[str] = ..., rail: _Optional[_Union[CreditLotRail, str]] = ..., recourse: _Optional[_Union[CreditLotRecourse, str]] = ..., kind: _Optional[_Union[CreditLotTransition.Kind, str]] = ..., origin_payment_id: _Optional[str] = ..., source_event_id: _Optional[str] = ..., source_event_type: _Optional[str] = ..., atomic_delta: _Optional[str] = ..., asset_id: _Optional[str] = ..., decimals: _Optional[int] = ..., transition_id: _Optional[str] = ..., livemode: _Optional[bool] = ...) -> None: ...

class MoneyEvent(_message.Message):
    __slots__ = ("id", "external_id", "adapter_id", "account_id", "book_id", "amount_minor", "currency", "occurred_at", "fetched_at", "basis", "description", "category", "credit_lot_transition")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    ADAPTER_ID_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    BOOK_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_MINOR_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    OCCURRED_AT_FIELD_NUMBER: _ClassVar[int]
    FETCHED_AT_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    CREDIT_LOT_TRANSITION_FIELD_NUMBER: _ClassVar[int]
    id: str
    external_id: str
    adapter_id: str
    account_id: str
    book_id: str
    amount_minor: int
    currency: str
    occurred_at: _timestamp_pb2.Timestamp
    fetched_at: _timestamp_pb2.Timestamp
    basis: Basis
    description: str
    category: str
    credit_lot_transition: CreditLotTransition
    def __init__(self, id: _Optional[str] = ..., external_id: _Optional[str] = ..., adapter_id: _Optional[str] = ..., account_id: _Optional[str] = ..., book_id: _Optional[str] = ..., amount_minor: _Optional[int] = ..., currency: _Optional[str] = ..., occurred_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., fetched_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., basis: _Optional[_Union[Basis, str]] = ..., description: _Optional[str] = ..., category: _Optional[str] = ..., credit_lot_transition: _Optional[_Union[CreditLotTransition, _Mapping]] = ...) -> None: ...

class AuditEntry(_message.Message):
    __slots__ = ("id", "entity_type", "entity_id", "actor", "reason", "prior_value", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    ENTITY_TYPE_FIELD_NUMBER: _ClassVar[int]
    ENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PRIOR_VALUE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    entity_type: str
    entity_id: str
    actor: str
    reason: str
    prior_value: str
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., entity_type: _Optional[str] = ..., entity_id: _Optional[str] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ..., prior_value: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Posting(_message.Message):
    __slots__ = ("id", "event", "reversal_of", "actor", "audit", "crypto_receipt_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_FIELD_NUMBER: _ClassVar[int]
    REVERSAL_OF_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    AUDIT_FIELD_NUMBER: _ClassVar[int]
    CRYPTO_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    event: MoneyEvent
    reversal_of: str
    actor: str
    audit: _containers.RepeatedCompositeFieldContainer[AuditEntry]
    crypto_receipt_id: str
    def __init__(self, id: _Optional[str] = ..., event: _Optional[_Union[MoneyEvent, _Mapping]] = ..., reversal_of: _Optional[str] = ..., actor: _Optional[str] = ..., audit: _Optional[_Iterable[_Union[AuditEntry, _Mapping]]] = ..., crypto_receipt_id: _Optional[str] = ...) -> None: ...
