"""Small deterministic helpers for owner-generated Markdown tables."""


def escape_cell(value: str) -> str:
    return value.replace("|", "\\|").replace("\n", " ")


def render_table(headers: list[str], rows: list[list[str]]) -> str:
    if not headers or any(len(row) != len(headers) for row in rows):
        raise ValueError("table rows must match a non-empty header")
    header = "| " + " | ".join(escape_cell(value) for value in headers) + " |"
    divider = "|" + "|".join("---" for _ in headers) + "|"
    body = ["| " + " | ".join(escape_cell(value) for value in row) + " |" for row in rows]
    return "\n".join([header, divider, *body])


def replace_marked_section(document: str, begin: str, end: str, table: str) -> str:
    if document.count(begin) != 1 or document.count(end) != 1:
        raise ValueError("reference must contain exactly one generated-table marker pair")
    start = document.index(begin) + len(begin)
    finish = document.index(end)
    if finish < start:
        raise ValueError("generated-table markers are out of order")
    return document[:start] + "\n" + table + "\n" + document[finish:]
