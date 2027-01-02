from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class InpaintParams(_message.Message):
    __slots__ = ("crop_to_mask", "context_pixels", "max_edge_px", "neutralize_masked_pixels")
    CROP_TO_MASK_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_PIXELS_FIELD_NUMBER: _ClassVar[int]
    MAX_EDGE_PX_FIELD_NUMBER: _ClassVar[int]
    NEUTRALIZE_MASKED_PIXELS_FIELD_NUMBER: _ClassVar[int]
    crop_to_mask: bool
    context_pixels: int
    max_edge_px: int
    neutralize_masked_pixels: bool
    def __init__(self, crop_to_mask: _Optional[bool] = ..., context_pixels: _Optional[int] = ..., max_edge_px: _Optional[int] = ..., neutralize_masked_pixels: _Optional[bool] = ...) -> None: ...
