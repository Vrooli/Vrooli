"""Small EAN-13 encoder for Book Studio's reserved ISBN barcode area.

Encoding rules follow GS1 General Specifications §5.2.2.1 and Table 5-5;
check digits follow §7.9. This is a direct implementation of the standard,
not a port of the unavailable `print-barcode` vendor source.
"""
from __future__ import annotations

import html
import re

_L = ("0001101", "0011001", "0010011", "0111101", "0100011", "0110001", "0101111", "0111011", "0110111", "0001011")
_G = ("0100111", "0110011", "0011011", "0100001", "0011101", "0111001", "0000101", "0010001", "0001001", "0010111")
_R = ("1110010", "1100110", "1101100", "1000010", "1011100", "1001110", "1010000", "1000100", "1001000", "1110100")
_PARITY = ("AAAAAA", "AABABB", "AABBAB", "AABBBA", "ABAABB", "ABBAAB", "ABBBAA", "ABABAB", "ABABBA", "ABBABA")


def ean13_digits(value: str) -> str:
    """Return 13 EAN digits, calculating or validating the final check digit."""
    if not isinstance(value, str) or not re.fullmatch(r"[0-9]{12,13}", value):
        raise ValueError("EAN-13 input must contain exactly 12 or 13 ASCII digits")
    check = (10 - sum(int(digit) * (1 if index % 2 == 0 else 3) for index, digit in enumerate(value[:12])) % 10) % 10
    expected = value[:12] + str(check)
    if len(value) == 13 and value != expected:
        raise ValueError(f"EAN-13 check digit mismatch: expected {expected[-1]}")
    return expected


def isbn_ean13(value: str) -> str:
    """Validate ISBN-13 Bookland prefix and return its checked EAN digits."""
    digits = ean13_digits(value)
    if not digits.startswith(("978", "979")):
        raise ValueError("ISBN barcode must use the Bookland 978 or 979 prefix")
    return digits


def ean13_svg(value: str) -> str:
    """Render an EAN-13 vector symbol sized for the KDP 2 × 1.2 inch box."""
    digits = ean13_digits(value)
    parity = _PARITY[int(digits[0])]
    left = "".join((_L if mode == "A" else _G)[int(digit)] for mode, digit in zip(parity, digits[1:7]))
    right = "".join(_R[int(digit)] for digit in digits[7:])
    modules = "101" + left + "01010" + right + "101"
    x0, module, bar_y, bar_height, guard_height = 12.5, 1, 0, 54, 60
    bars = []
    for index, bit in enumerate(modules):
        if bit == "1":
            guard = index < 3 or 45 <= index < 50 or index >= 92
            bars.append(f'<rect x="{x0 + index * module:g}" y="{bar_y}" width="{module}" height="{guard_height if guard else bar_height}"/>')
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" width="2in" height="1.2in" '
        'viewBox="0 0 120 72" role="img" aria-label="EAN-13 barcode ' + html.escape(digits) + '">'
        '<rect width="120" height="72" fill="#fff"/><g fill="#000">' + "".join(bars) +
        '</g><text x="60" y="68" text-anchor="middle" font-family="Arial,sans-serif" '
        'font-size="7" fill="#000">' + digits + '</text></svg>'
    )
