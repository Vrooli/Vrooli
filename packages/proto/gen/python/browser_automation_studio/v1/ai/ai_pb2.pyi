import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class WaitUntil(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WAIT_UNTIL_UNSPECIFIED: _ClassVar[WaitUntil]
    WAIT_UNTIL_LOAD: _ClassVar[WaitUntil]
    WAIT_UNTIL_DOMCONTENTLOADED: _ClassVar[WaitUntil]
    WAIT_UNTIL_NETWORKIDLE: _ClassVar[WaitUntil]
WAIT_UNTIL_UNSPECIFIED: WaitUntil
WAIT_UNTIL_LOAD: WaitUntil
WAIT_UNTIL_DOMCONTENTLOADED: WaitUntil
WAIT_UNTIL_NETWORKIDLE: WaitUntil

class AIInferenceReceipt(_message.Message):
    __slots__ = ("root_operation_id", "billing_operation_id", "source", "provider", "model", "provider_calls_made", "input_tokens", "output_tokens", "input_tokens_provenance", "output_tokens_provenance", "cost_micros", "cost_provenance", "credits_charged", "accounting_status", "applied")
    ROOT_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    BILLING_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_CALLS_MADE_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    COST_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    CREDITS_CHARGED_FIELD_NUMBER: _ClassVar[int]
    ACCOUNTING_STATUS_FIELD_NUMBER: _ClassVar[int]
    APPLIED_FIELD_NUMBER: _ClassVar[int]
    root_operation_id: str
    billing_operation_id: str
    source: str
    provider: str
    model: str
    provider_calls_made: int
    input_tokens: str
    output_tokens: str
    input_tokens_provenance: str
    output_tokens_provenance: str
    cost_micros: str
    cost_provenance: str
    credits_charged: str
    accounting_status: str
    applied: AIInferenceAppliedSettings
    def __init__(self, root_operation_id: _Optional[str] = ..., billing_operation_id: _Optional[str] = ..., source: _Optional[str] = ..., provider: _Optional[str] = ..., model: _Optional[str] = ..., provider_calls_made: _Optional[int] = ..., input_tokens: _Optional[str] = ..., output_tokens: _Optional[str] = ..., input_tokens_provenance: _Optional[str] = ..., output_tokens_provenance: _Optional[str] = ..., cost_micros: _Optional[str] = ..., cost_provenance: _Optional[str] = ..., credits_charged: _Optional[str] = ..., accounting_status: _Optional[str] = ..., applied: _Optional[_Union[AIInferenceAppliedSettings, _Mapping]] = ...) -> None: ...

class AIInferenceAppliedSettings(_message.Message):
    __slots__ = ("max_output_tokens_effective", "max_output_tokens_source", "temperature_sent", "temperature_support")
    MAX_OUTPUT_TOKENS_EFFECTIVE_FIELD_NUMBER: _ClassVar[int]
    MAX_OUTPUT_TOKENS_SOURCE_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_SENT_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_SUPPORT_FIELD_NUMBER: _ClassVar[int]
    max_output_tokens_effective: int
    max_output_tokens_source: str
    temperature_sent: float
    temperature_support: str
    def __init__(self, max_output_tokens_effective: _Optional[int] = ..., max_output_tokens_source: _Optional[str] = ..., temperature_sent: _Optional[float] = ..., temperature_support: _Optional[str] = ...) -> None: ...

class Viewport(_message.Message):
    __slots__ = ("width", "height", "device_scale_factor")
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    DEVICE_SCALE_FACTOR_FIELD_NUMBER: _ClassVar[int]
    width: int
    height: int
    device_scale_factor: float
    def __init__(self, width: _Optional[int] = ..., height: _Optional[int] = ..., device_scale_factor: _Optional[float] = ...) -> None: ...

class Rectangle(_message.Message):
    __slots__ = ("x", "y", "width", "height")
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    x: float
    y: float
    width: float
    height: float
    def __init__(self, x: _Optional[float] = ..., y: _Optional[float] = ..., width: _Optional[float] = ..., height: _Optional[float] = ...) -> None: ...

class SelectorOption(_message.Message):
    __slots__ = ("selector", "type", "robustness", "fallback")
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    ROBUSTNESS_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_FIELD_NUMBER: _ClassVar[int]
    selector: str
    type: str
    robustness: float
    fallback: bool
    def __init__(self, selector: _Optional[str] = ..., type: _Optional[str] = ..., robustness: _Optional[float] = ..., fallback: _Optional[bool] = ...) -> None: ...

class ElementInfo(_message.Message):
    __slots__ = ("text", "tag_name", "type", "selectors", "bounding_box", "confidence", "category", "attributes")
    class AttributesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    TEXT_FIELD_NUMBER: _ClassVar[int]
    TAG_NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    SELECTORS_FIELD_NUMBER: _ClassVar[int]
    BOUNDING_BOX_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    text: str
    tag_name: str
    type: str
    selectors: _containers.RepeatedCompositeFieldContainer[SelectorOption]
    bounding_box: Rectangle
    confidence: float
    category: str
    attributes: _containers.ScalarMap[str, str]
    def __init__(self, text: _Optional[str] = ..., tag_name: _Optional[str] = ..., type: _Optional[str] = ..., selectors: _Optional[_Iterable[_Union[SelectorOption, _Mapping]]] = ..., bounding_box: _Optional[_Union[Rectangle, _Mapping]] = ..., confidence: _Optional[float] = ..., category: _Optional[str] = ..., attributes: _Optional[_Mapping[str, str]] = ...) -> None: ...

class PageContext(_message.Message):
    __slots__ = ("title", "url", "has_login", "has_search", "form_count", "button_count", "link_count")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    HAS_LOGIN_FIELD_NUMBER: _ClassVar[int]
    HAS_SEARCH_FIELD_NUMBER: _ClassVar[int]
    FORM_COUNT_FIELD_NUMBER: _ClassVar[int]
    BUTTON_COUNT_FIELD_NUMBER: _ClassVar[int]
    LINK_COUNT_FIELD_NUMBER: _ClassVar[int]
    title: str
    url: str
    has_login: bool
    has_search: bool
    form_count: int
    button_count: int
    link_count: int
    def __init__(self, title: _Optional[str] = ..., url: _Optional[str] = ..., has_login: _Optional[bool] = ..., has_search: _Optional[bool] = ..., form_count: _Optional[int] = ..., button_count: _Optional[int] = ..., link_count: _Optional[int] = ...) -> None: ...

class AISuggestion(_message.Message):
    __slots__ = ("action", "description", "element_text", "selector", "confidence", "category", "reasoning")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_TEXT_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    REASONING_FIELD_NUMBER: _ClassVar[int]
    action: str
    description: str
    element_text: str
    selector: str
    confidence: float
    category: str
    reasoning: str
    def __init__(self, action: _Optional[str] = ..., description: _Optional[str] = ..., element_text: _Optional[str] = ..., selector: _Optional[str] = ..., confidence: _Optional[float] = ..., category: _Optional[str] = ..., reasoning: _Optional[str] = ...) -> None: ...

class ConsoleLog(_message.Message):
    __slots__ = ("level", "message", "timestamp")
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    level: str
    message: str
    timestamp: _timestamp_pb2.Timestamp
    def __init__(self, level: _Optional[str] = ..., message: _Optional[str] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ElementHierarchyEntry(_message.Message):
    __slots__ = ("element", "selector", "depth", "path", "path_summary")
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    PATH_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    element: ElementInfo
    selector: str
    depth: int
    path: _containers.RepeatedScalarFieldContainer[str]
    path_summary: str
    def __init__(self, element: _Optional[_Union[ElementInfo, _Mapping]] = ..., selector: _Optional[str] = ..., depth: _Optional[int] = ..., path: _Optional[_Iterable[str]] = ..., path_summary: _Optional[str] = ...) -> None: ...

class ElementSelectionResult(_message.Message):
    __slots__ = ("element", "candidates", "selected_index")
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    SELECTED_INDEX_FIELD_NUMBER: _ClassVar[int]
    element: ElementInfo
    candidates: _containers.RepeatedCompositeFieldContainer[ElementHierarchyEntry]
    selected_index: int
    def __init__(self, element: _Optional[_Union[ElementInfo, _Mapping]] = ..., candidates: _Optional[_Iterable[_Union[ElementHierarchyEntry, _Mapping]]] = ..., selected_index: _Optional[int] = ...) -> None: ...

class TakePreviewScreenshotRequest(_message.Message):
    __slots__ = ("url", "viewport", "wait_for", "wait_until", "settle_ms")
    URL_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_FIELD_NUMBER: _ClassVar[int]
    WAIT_FOR_FIELD_NUMBER: _ClassVar[int]
    WAIT_UNTIL_FIELD_NUMBER: _ClassVar[int]
    SETTLE_MS_FIELD_NUMBER: _ClassVar[int]
    url: str
    viewport: Viewport
    wait_for: str
    wait_until: WaitUntil
    settle_ms: int
    def __init__(self, url: _Optional[str] = ..., viewport: _Optional[_Union[Viewport, _Mapping]] = ..., wait_for: _Optional[str] = ..., wait_until: _Optional[_Union[WaitUntil, str]] = ..., settle_ms: _Optional[int] = ...) -> None: ...

class TakePreviewScreenshotResponse(_message.Message):
    __slots__ = ("screenshot_png", "content_type", "console_logs", "url", "captured_at", "duration_ms", "viewport_width", "viewport_height", "events")
    SCREENSHOT_PNG_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONSOLE_LOGS_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_WIDTH_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    screenshot_png: bytes
    content_type: str
    console_logs: _containers.RepeatedCompositeFieldContainer[ConsoleLog]
    url: str
    captured_at: _timestamp_pb2.Timestamp
    duration_ms: int
    viewport_width: int
    viewport_height: int
    events: _containers.RepeatedCompositeFieldContainer[_struct_pb2.Struct]
    def __init__(self, screenshot_png: _Optional[bytes] = ..., content_type: _Optional[str] = ..., console_logs: _Optional[_Iterable[_Union[ConsoleLog, _Mapping]]] = ..., url: _Optional[str] = ..., captured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., duration_ms: _Optional[int] = ..., viewport_width: _Optional[int] = ..., viewport_height: _Optional[int] = ..., events: _Optional[_Iterable[_Union[_struct_pb2.Struct, _Mapping]]] = ...) -> None: ...

class GetLinkPreviewRequest(_message.Message):
    __slots__ = ("url",)
    URL_FIELD_NUMBER: _ClassVar[int]
    url: str
    def __init__(self, url: _Optional[str] = ...) -> None: ...

class GetLinkPreviewResponse(_message.Message):
    __slots__ = ("found", "title", "description", "image", "favicon", "site_name")
    FOUND_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    FAVICON_FIELD_NUMBER: _ClassVar[int]
    SITE_NAME_FIELD_NUMBER: _ClassVar[int]
    found: bool
    title: str
    description: str
    image: str
    favicon: str
    site_name: str
    def __init__(self, found: _Optional[bool] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., image: _Optional[str] = ..., favicon: _Optional[str] = ..., site_name: _Optional[str] = ...) -> None: ...

class AnalyzeElementsRequest(_message.Message):
    __slots__ = ("url",)
    URL_FIELD_NUMBER: _ClassVar[int]
    url: str
    def __init__(self, url: _Optional[str] = ...) -> None: ...

class AnalyzeElementsResponse(_message.Message):
    __slots__ = ("success", "elements", "ai_suggestions", "page_context", "screenshot", "captured_at", "inference_receipt")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    AI_SUGGESTIONS_FIELD_NUMBER: _ClassVar[int]
    PAGE_CONTEXT_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    INFERENCE_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    success: bool
    elements: _containers.RepeatedCompositeFieldContainer[ElementInfo]
    ai_suggestions: _containers.RepeatedCompositeFieldContainer[AISuggestion]
    page_context: PageContext
    screenshot: str
    captured_at: _timestamp_pb2.Timestamp
    inference_receipt: AIInferenceReceipt
    def __init__(self, success: _Optional[bool] = ..., elements: _Optional[_Iterable[_Union[ElementInfo, _Mapping]]] = ..., ai_suggestions: _Optional[_Iterable[_Union[AISuggestion, _Mapping]]] = ..., page_context: _Optional[_Union[PageContext, _Mapping]] = ..., screenshot: _Optional[str] = ..., captured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., inference_receipt: _Optional[_Union[AIInferenceReceipt, _Mapping]] = ...) -> None: ...

class GetElementAtCoordinateRequest(_message.Message):
    __slots__ = ("url", "x", "y")
    URL_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    url: str
    x: int
    y: int
    def __init__(self, url: _Optional[str] = ..., x: _Optional[int] = ..., y: _Optional[int] = ...) -> None: ...

class GetElementAtCoordinateResponse(_message.Message):
    __slots__ = ("selection",)
    SELECTION_FIELD_NUMBER: _ClassVar[int]
    selection: ElementSelectionResult
    def __init__(self, selection: _Optional[_Union[ElementSelectionResult, _Mapping]] = ...) -> None: ...

class AIAnalyzeElementsRequest(_message.Message):
    __slots__ = ("url", "intent", "screenshot")
    URL_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_FIELD_NUMBER: _ClassVar[int]
    url: str
    intent: str
    screenshot: str
    def __init__(self, url: _Optional[str] = ..., intent: _Optional[str] = ..., screenshot: _Optional[str] = ...) -> None: ...

class AIAnalyzeElementsResponse(_message.Message):
    __slots__ = ("suggestions", "inference_receipt")
    SUGGESTIONS_FIELD_NUMBER: _ClassVar[int]
    INFERENCE_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    suggestions: _containers.RepeatedCompositeFieldContainer[ElementInfo]
    inference_receipt: AIInferenceReceipt
    def __init__(self, suggestions: _Optional[_Iterable[_Union[ElementInfo, _Mapping]]] = ..., inference_receipt: _Optional[_Union[AIInferenceReceipt, _Mapping]] = ...) -> None: ...

class GetDOMTreeRequest(_message.Message):
    __slots__ = ("url", "wait_for", "wait_until", "settle_ms", "computed", "max_nodes")
    URL_FIELD_NUMBER: _ClassVar[int]
    WAIT_FOR_FIELD_NUMBER: _ClassVar[int]
    WAIT_UNTIL_FIELD_NUMBER: _ClassVar[int]
    SETTLE_MS_FIELD_NUMBER: _ClassVar[int]
    COMPUTED_FIELD_NUMBER: _ClassVar[int]
    MAX_NODES_FIELD_NUMBER: _ClassVar[int]
    url: str
    wait_for: str
    wait_until: WaitUntil
    settle_ms: int
    computed: bool
    max_nodes: int
    def __init__(self, url: _Optional[str] = ..., wait_for: _Optional[str] = ..., wait_until: _Optional[_Union[WaitUntil, str]] = ..., settle_ms: _Optional[int] = ..., computed: _Optional[bool] = ..., max_nodes: _Optional[int] = ...) -> None: ...

class GetDOMTreeResponse(_message.Message):
    __slots__ = ("tree",)
    TREE_FIELD_NUMBER: _ClassVar[int]
    tree: _struct_pb2.Struct
    def __init__(self, tree: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class CreditPolicyInfo(_message.Message):
    __slots__ = ("requires_credits", "credits_per_step", "bypass_conditions")
    REQUIRES_CREDITS_FIELD_NUMBER: _ClassVar[int]
    CREDITS_PER_STEP_FIELD_NUMBER: _ClassVar[int]
    BYPASS_CONDITIONS_FIELD_NUMBER: _ClassVar[int]
    requires_credits: bool
    credits_per_step: int
    bypass_conditions: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, requires_credits: _Optional[bool] = ..., credits_per_step: _Optional[int] = ..., bypass_conditions: _Optional[_Iterable[str]] = ...) -> None: ...

class NavigatorInfo(_message.Message):
    __slots__ = ("type", "available", "description", "credit_policy", "allowed_sources", "unavailable_reason")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    CREDIT_POLICY_FIELD_NUMBER: _ClassVar[int]
    ALLOWED_SOURCES_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    type: str
    available: bool
    description: str
    credit_policy: CreditPolicyInfo
    allowed_sources: _containers.RepeatedScalarFieldContainer[str]
    unavailable_reason: str
    def __init__(self, type: _Optional[str] = ..., available: _Optional[bool] = ..., description: _Optional[str] = ..., credit_policy: _Optional[_Union[CreditPolicyInfo, _Mapping]] = ..., allowed_sources: _Optional[_Iterable[str]] = ..., unavailable_reason: _Optional[str] = ...) -> None: ...

class ListNavigatorsRequest(_message.Message):
    __slots__ = ("client_source",)
    CLIENT_SOURCE_FIELD_NUMBER: _ClassVar[int]
    client_source: str
    def __init__(self, client_source: _Optional[str] = ...) -> None: ...

class ListNavigatorsResponse(_message.Message):
    __slots__ = ("navigators", "default")
    NAVIGATORS_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_FIELD_NUMBER: _ClassVar[int]
    navigators: _containers.RepeatedCompositeFieldContainer[NavigatorInfo]
    default: str
    def __init__(self, navigators: _Optional[_Iterable[_Union[NavigatorInfo, _Mapping]]] = ..., default: _Optional[str] = ...) -> None: ...

class NavigationPostcondition(_message.Message):
    __slots__ = ("selector", "mode", "expected")
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    selector: str
    mode: str
    expected: str
    def __init__(self, selector: _Optional[str] = ..., mode: _Optional[str] = ..., expected: _Optional[str] = ...) -> None: ...

class NavigationExtraction(_message.Message):
    __slots__ = ("name", "selector", "attribute", "limit")
    NAME_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    name: str
    selector: str
    attribute: str
    limit: int
    def __init__(self, name: _Optional[str] = ..., selector: _Optional[str] = ..., attribute: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class StartNavigationRequest(_message.Message):
    __slots__ = ("session_id", "prompt", "model", "max_steps", "api_key", "navigator_type", "client_source", "effect_policy", "postconditions", "extraction", "observation_mode", "ai_source", "max_spend_micros")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PROMPT_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    MAX_STEPS_FIELD_NUMBER: _ClassVar[int]
    API_KEY_FIELD_NUMBER: _ClassVar[int]
    NAVIGATOR_TYPE_FIELD_NUMBER: _ClassVar[int]
    CLIENT_SOURCE_FIELD_NUMBER: _ClassVar[int]
    EFFECT_POLICY_FIELD_NUMBER: _ClassVar[int]
    POSTCONDITIONS_FIELD_NUMBER: _ClassVar[int]
    EXTRACTION_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_MODE_FIELD_NUMBER: _ClassVar[int]
    AI_SOURCE_FIELD_NUMBER: _ClassVar[int]
    MAX_SPEND_MICROS_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    prompt: str
    model: str
    max_steps: int
    api_key: str
    navigator_type: str
    client_source: str
    effect_policy: str
    postconditions: _containers.RepeatedCompositeFieldContainer[NavigationPostcondition]
    extraction: _containers.RepeatedCompositeFieldContainer[NavigationExtraction]
    observation_mode: str
    ai_source: str
    max_spend_micros: int
    def __init__(self, session_id: _Optional[str] = ..., prompt: _Optional[str] = ..., model: _Optional[str] = ..., max_steps: _Optional[int] = ..., api_key: _Optional[str] = ..., navigator_type: _Optional[str] = ..., client_source: _Optional[str] = ..., effect_policy: _Optional[str] = ..., postconditions: _Optional[_Iterable[_Union[NavigationPostcondition, _Mapping]]] = ..., extraction: _Optional[_Iterable[_Union[NavigationExtraction, _Mapping]]] = ..., observation_mode: _Optional[str] = ..., ai_source: _Optional[str] = ..., max_spend_micros: _Optional[int] = ...) -> None: ...

class StartNavigationResponse(_message.Message):
    __slots__ = ("navigation_id", "status", "model", "max_steps", "navigator_type")
    NAVIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    MAX_STEPS_FIELD_NUMBER: _ClassVar[int]
    NAVIGATOR_TYPE_FIELD_NUMBER: _ClassVar[int]
    navigation_id: str
    status: str
    model: str
    max_steps: int
    navigator_type: str
    def __init__(self, navigation_id: _Optional[str] = ..., status: _Optional[str] = ..., model: _Optional[str] = ..., max_steps: _Optional[int] = ..., navigator_type: _Optional[str] = ...) -> None: ...

class GetNavigationStatusRequest(_message.Message):
    __slots__ = ("navigation_id", "wait_millis")
    NAVIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    WAIT_MILLIS_FIELD_NUMBER: _ClassVar[int]
    navigation_id: str
    wait_millis: int
    def __init__(self, navigation_id: _Optional[str] = ..., wait_millis: _Optional[int] = ...) -> None: ...

class NavigationStep(_message.Message):
    __slots__ = ("index", "action_type", "selector", "value", "url", "description", "success", "error", "at", "inference_receipt", "inference_attempted", "observation_mode", "observation_selection", "observation_reason", "observation_ms", "inference_ms")
    INDEX_FIELD_NUMBER: _ClassVar[int]
    ACTION_TYPE_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    INFERENCE_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    INFERENCE_ATTEMPTED_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_MODE_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_SELECTION_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_REASON_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_MS_FIELD_NUMBER: _ClassVar[int]
    INFERENCE_MS_FIELD_NUMBER: _ClassVar[int]
    index: int
    action_type: str
    selector: str
    value: str
    url: str
    description: str
    success: bool
    error: str
    at: _timestamp_pb2.Timestamp
    inference_receipt: AIInferenceReceipt
    inference_attempted: bool
    observation_mode: str
    observation_selection: str
    observation_reason: str
    observation_ms: int
    inference_ms: int
    def __init__(self, index: _Optional[int] = ..., action_type: _Optional[str] = ..., selector: _Optional[str] = ..., value: _Optional[str] = ..., url: _Optional[str] = ..., description: _Optional[str] = ..., success: _Optional[bool] = ..., error: _Optional[str] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., inference_receipt: _Optional[_Union[AIInferenceReceipt, _Mapping]] = ..., inference_attempted: _Optional[bool] = ..., observation_mode: _Optional[str] = ..., observation_selection: _Optional[str] = ..., observation_reason: _Optional[str] = ..., observation_ms: _Optional[int] = ..., inference_ms: _Optional[int] = ...) -> None: ...

class GetNavigationStatusResponse(_message.Message):
    __slots__ = ("navigation_id", "session_id", "status", "step_count", "total_tokens", "started_at", "navigator_type", "terminal", "steps", "verified_success", "extracted_data", "verification_error", "final_url", "error", "summary", "total_duration_ms")
    NAVIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    STEP_COUNT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_TOKENS_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    NAVIGATOR_TYPE_FIELD_NUMBER: _ClassVar[int]
    TERMINAL_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_SUCCESS_FIELD_NUMBER: _ClassVar[int]
    EXTRACTED_DATA_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_ERROR_FIELD_NUMBER: _ClassVar[int]
    FINAL_URL_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    TOTAL_DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    navigation_id: str
    session_id: str
    status: str
    step_count: int
    total_tokens: int
    started_at: _timestamp_pb2.Timestamp
    navigator_type: str
    terminal: bool
    steps: _containers.RepeatedCompositeFieldContainer[NavigationStep]
    verified_success: bool
    extracted_data: _struct_pb2.Struct
    verification_error: str
    final_url: str
    error: str
    summary: str
    total_duration_ms: int
    def __init__(self, navigation_id: _Optional[str] = ..., session_id: _Optional[str] = ..., status: _Optional[str] = ..., step_count: _Optional[int] = ..., total_tokens: _Optional[int] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., navigator_type: _Optional[str] = ..., terminal: _Optional[bool] = ..., steps: _Optional[_Iterable[_Union[NavigationStep, _Mapping]]] = ..., verified_success: _Optional[bool] = ..., extracted_data: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., verification_error: _Optional[str] = ..., final_url: _Optional[str] = ..., error: _Optional[str] = ..., summary: _Optional[str] = ..., total_duration_ms: _Optional[int] = ...) -> None: ...

class AbortNavigationRequest(_message.Message):
    __slots__ = ("navigation_id",)
    NAVIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    navigation_id: str
    def __init__(self, navigation_id: _Optional[str] = ...) -> None: ...

class AbortNavigationResponse(_message.Message):
    __slots__ = ("navigation_id", "status", "message")
    NAVIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    navigation_id: str
    status: str
    message: str
    def __init__(self, navigation_id: _Optional[str] = ..., status: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...

class ResumeNavigationRequest(_message.Message):
    __slots__ = ("navigation_id",)
    NAVIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    navigation_id: str
    def __init__(self, navigation_id: _Optional[str] = ...) -> None: ...

class ResumeNavigationResponse(_message.Message):
    __slots__ = ("navigation_id", "status", "message")
    NAVIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    navigation_id: str
    status: str
    message: str
    def __init__(self, navigation_id: _Optional[str] = ..., status: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...
