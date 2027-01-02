"""Read-only transports for the evaluation. The Vrooli route uses its public RPCs."""
import http.client
import json
import re
import socket
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

ARXIV = "https://export.arxiv.org/api/query"
CROSSREF = "https://api.crossref.org/works"
DELPHI = "https://delphi.science/api/v1"
GITHUB = "https://api.github.com/search/issues"
MATLAS = "https://matlas.ai/api/search"
OPENALEX = "https://api.openalex.org/works"
PALOMAR = "https://data.palomar-registry.org"
SEMANTIC_SCHOLAR = "https://api.semanticscholar.org/graph/v1"
THEOREMSEARCH = "https://api.theoremsearch.com/search"
WEB_RPC = "/vrooli.web_search.v1.livesearch.LiveSearchService/Search"
SCHOLARLY_RPC = "/vrooli.web_search.v1.scholarly.ScholarlyService/"
ATOM = "{http://www.w3.org/2005/Atom}"
ARXIV_XML = "{http://arxiv.org/schemas/atom}"
OPEN_SEARCH_XML = "{http://a9.com/-/spec/opensearch/1.1/}"
ARXIV_ID = re.compile(r"(?:[a-z][a-z.\-]*/\d{7}|\d{4}\.\d{4,5})(?:v\d+)?", re.I)
MINIMUM_REQUEST_INTERVALS = {"arxiv": 3.0, "crossref": 1.0}
DIRECT = ("arxiv", "crossref", "delphi", "github", "openalex", "palomar", "palomar-index",
          "semantic-scholar", "theoremsearch", "matlas")
ROUTES = ("general-web", "searxng", "vrooli-scholarly", "vrooli-matlas", *DIRECT)
FAILED = {"quota", "timeout", "unavailable", "invalid_response", "input_error"}
WITHDRAWN = re.compile(r"\bwithdrawn\b", re.I)
USAGE_HEADERS = ("x-ratelimit-limit", "x-ratelimit-remaining", "x-ratelimit-credits-used",
                 "x-rate-limit-limit", "x-rate-limit-interval")


def request(url, timeout, *, params=None, payload=None, response_format="json",
            missing_is_empty=False, connect=False):
    if params:
        url += "?" + urllib.parse.urlencode(params)
    headers = {"User-Agent": "Vrooli-Scholarly-Evaluation/1.0",
               "Accept": "application/atom+xml" if response_format == "xml" else "application/json"}
    data = None
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        headers["Content-Type"] = "application/json"
    if connect:
        headers["Connect-Protocol-Version"] = "1"
    evidence = {"method": "POST" if payload is not None else "GET", "url": url}
    if payload is not None:
        evidence["body"] = payload
    start = time.monotonic()
    body = None
    try:
        with urllib.request.urlopen(urllib.request.Request(url, data, headers), timeout=timeout) as response:
            raw = response.read(8 * 1024 * 1024 + 1)
            evidence["http_status"] = response.status
            evidence["response_bytes"] = len(raw)
            usage = {name: response.headers[name] for name in USAGE_HEADERS if name in response.headers}
            if usage:
                evidence["usage_headers"] = usage
            if len(raw) > 8 * 1024 * 1024:
                raise ValueError("response exceeds 8 MiB")
            body = ET.fromstring(raw) if response_format == "xml" else json.loads(raw)
            evidence["status"] = "ok"
    except urllib.error.HTTPError as error:
        with error:
            evidence.update(http_status=error.code, detail=f"HTTP {error.code}")
            if connect:
                try:
                    error_body = json.loads(error.read(4096))
                    if isinstance(error_body, dict):
                        evidence["rpc_code"] = error_body.get("code")
                        evidence["detail"] = str(error_body.get("message") or evidence["detail"])[:300]
                except (ValueError, OSError, http.client.HTTPException):
                    pass
            if error.headers.get("Retry-After"):
                evidence["retry_after"] = error.headers["Retry-After"]
            if error.code == 404 and missing_is_empty:
                evidence["status"] = "empty"
            elif error.code == 429:
                evidence["status"] = "quota"
            elif error.code in (408, 504):
                evidence["status"] = "timeout"
            elif error.code in (400, 405, 422):
                evidence["status"] = "input_error"
            else:
                evidence["status"] = "unavailable"
    except (TimeoutError, urllib.error.URLError) as error:
        reason = error.reason if isinstance(error, urllib.error.URLError) else error
        status = "timeout" if isinstance(reason, (TimeoutError, socket.timeout)) else "unavailable"
        evidence.update(status=status, detail=str(reason))
    except (http.client.HTTPException, OSError) as error:
        evidence.update(status="unavailable", detail=str(error))
    except (ValueError, ET.ParseError, UnicodeError) as error:
        evidence.update(status="invalid_response", detail=str(error))
    evidence["duration_ms"] = round((time.monotonic() - start) * 1000)
    return body, evidence


def candidate(*, identifier="", url="", title="", **fields):
    return {key: value for key, value in
            {"id": identifier, "url": url, "title": title, **fields}.items()
            if value is not None and value != ""}


def direct_arxiv(case, query, limit, timeout):
    params = {"id_list": case["identifier"]} if case["kind"] == "lookup" else {
        "search_query": query, "max_results": limit}
    body, receipt = request(ARXIV, timeout, params=params, response_format="xml")
    rows = []
    if body is not None:
        total = body.findtext(OPEN_SEARCH_XML + "totalResults", "")
        if body.tag != ATOM + "feed" or not total.isdecimal():
            raise ValueError("expected an Atom feed with a total result count")
        for entry in body.findall(ATOM + "entry"):
            entry_url = entry.findtext(ATOM + "id", "")
            arxiv_id = entry_url.split("/abs/", 1)[-1]
            if not ARXIV_ID.fullmatch(arxiv_id):
                raise ValueError(f"unexpected arXiv entry ID {entry_url!r}")
            comment = entry.findtext(ARXIV_XML + "comment", "")
            rows.append(candidate(url=entry_url, title=" ".join(entry.findtext(ATOM + "title", "").split()),
                                  arxiv=arxiv_id, doi=entry.findtext(ARXIV_XML + "doi"),
                                  publication_status="withdrawn" if WITHDRAWN.search(comment) else None))
        if bool(int(total)) != bool(rows):
            raise ValueError("Atom feed entries disagree with its result count")
    return rows, receipt


def direct_delphi(case, query, limit, timeout):
    if case["kind"] == "lookup":
        record_id = query.removeprefix("id:")
        body, receipt = request(f"{DELPHI}/get/{urllib.parse.quote(record_id, safe='/')}",
                                timeout, missing_is_empty=True)
        items = [body] if body is not None else []
    else:
        body, receipt = request(f"{DELPHI}/find", timeout, params={"q": query, "limit": limit})
        items = items_at(body, "results")
    return [
        candidate(identifier=item["id"], url=item.get("url") or item.get("page"), title=item["title"],
                  page=item.get("page"), source=item.get("source"),
                  publication_status=publication_status(item))
        for item in items
    ], receipt


def direct_openalex(case, query, limit, timeout):
    if case["kind"] == "lookup":
        identifier = lookup_doi(case["identifier"])
        encoded = urllib.parse.quote(identifier, safe=":/")
        body, receipt = request(f"{OPENALEX}/https://doi.org/{encoded}", timeout, missing_is_empty=True)
        items = [body] if body is not None else []
    else:
        body, receipt = request(OPENALEX, timeout, params={"search": query, "per_page": limit})
        items = items_at(body, "results")
    rows = []
    for item in items:
        location = item.get("primary_location") or {}
        rows.append(candidate(identifier=item["id"], url=location.get("landing_page_url") or item["id"],
                              title=item.get("display_name"), doi=item.get("doi"),
                              arxiv=(item.get("ids") or {}).get("arxiv"),
                              publication_status="retracted" if item.get("is_retracted") is True else None))
    return rows, receipt


def direct_crossref(case, query, limit, timeout):
    if case["kind"] == "lookup":
        identifier = urllib.parse.quote(case["identifier"], safe="/")
        body, receipt = request(f"{CROSSREF}/{identifier}", timeout, missing_is_empty=True)
        items = [body["message"]] if body is not None else []
    else:
        body, receipt = request(CROSSREF, timeout, params={"query.bibliographic": query, "rows": limit})
        items = items_at(body["message"] if body is not None else None, "items")
    return [
        candidate(identifier=item["DOI"], doi=item["DOI"], url=item.get("URL"),
                  title=next(iter(item.get("title") or ()), None))
        for item in items
    ], receipt


def direct_semantic_scholar(case, query, limit, timeout):
    params = {"fields": "title,url,externalIds"}
    if case["kind"] == "lookup":
        identifier = case["identifier"]
        if ARXIV_ID.fullmatch(identifier):
            identifier = "ARXIV:" + re.sub(r"v\d+$", "", identifier)
        else:
            identifier = "DOI:" + identifier
        encoded = urllib.parse.quote(identifier, safe=":/")
        body, receipt = request(f"{SEMANTIC_SCHOLAR}/paper/{encoded}", timeout,
                                params=params, missing_is_empty=True)
        items = [body] if body is not None else []
    else:
        params.update(query=query, limit=limit)
        body, receipt = request(f"{SEMANTIC_SCHOLAR}/paper/search", timeout, params=params)
        items = items_at(body, "data", empty_if_total_zero=True)
    return [
        candidate(identifier=item["paperId"], title=item.get("title"), url=item.get("url"),
                  doi=(item.get("externalIds") or {}).get("DOI"),
                  arxiv=(item.get("externalIds") or {}).get("ArXiv"))
        for item in items
    ], receipt


def direct_github(query, limit, timeout):
    body, receipt = request(GITHUB, timeout, params={"q": query, "per_page": limit})
    if body is not None and body.get("incomplete_results"):
        receipt["detail"] = "GitHub search reports incomplete results"
        receipt["partial"] = True
    return [
        candidate(url=item["html_url"], title=item["title"])
        for item in items_at(body, "items")
    ], receipt


def direct_palomar(case, query, timeout, *, index=False):
    if case["kind"] == "lookup" and not index:
        encoded = urllib.parse.quote(case["identifier"], safe="")
        body, receipt = request(f"{PALOMAR}/entries/{encoded}.json", timeout, missing_is_empty=True)
        items = [body] if body is not None else []
    else:
        body, receipt = request(f"{PALOMAR}/api/v1/results", timeout, params={"q": query, "trust": "all"})
        items = items_at(body, "entries")
        if body is not None:
            receipt["source_revision"] = body.get("revision")
            if body.get("next"):
                receipt["more_results"] = True
    return [
        candidate(identifier=item["id"], title=item["title"], version=str(item["version"]),
                  url=f'{PALOMAR}/entries/{item["id"]}-v{item["version"]}.json')
        for item in items
    ], receipt


def direct_theoremsearch(query, limit, timeout):
    body, receipt = request(THEOREMSEARCH, timeout, payload={"query": query, "n_results": limit})
    rows = []
    for item in items_at(body, "theorems"):
        paper = item.get("paper") or {}
        rows.append(candidate(identifier=str(item["theorem_id"]), title=paper.get("title"),
                              url=item.get("link") or paper.get("link"), name=item.get("name"),
                              statement=item.get("body"), source=paper.get("source"),
                              score=item.get("score")))
    return rows, receipt


def direct_matlas(query, limit, timeout):
    body, receipt = request(MATLAS, timeout, payload={"query": query, "num_results": max(10, limit)})
    items = [] if body is None else require_list(body)
    return [
        candidate(identifier=item["candidate_id"], title=item.get("title"), name=item.get("entity_name"),
                  doi=item.get("doi"), statement=item.get("statement"), source=item.get("type"))
        for item in items
    ], receipt


def general_web(query, limit, timeout, base_url):
    body, receipt = request(base_url.rstrip("/") + WEB_RPC, timeout,
                            payload={"query": query, "limit": limit, "synthesize": False}, connect=True)
    if body is not None:
        receipt.update(partial=bool(body.get("degraded") or body.get("degradedEngines")),
                       engine_issues=body.get("degradedEngines", []),
                       cached=bool(body.get("cached")))
        if body.get("degradedReason"):
            receipt["detail"] = body["degradedReason"]
    return web_rows(body, allow_omitted=True), receipt


def searxng(query, limit, timeout, base_url):
    body, receipt = request(base_url.rstrip("/") + "/search", timeout,
                            params={"q": query, "format": "json"})
    if body is not None:
        issues = body.get("unresponsive_engines", [])
        receipt.update(partial=bool(issues), engine_issues=issues)
    return web_rows(body), receipt


def web_rows(body, *, allow_omitted=False):
    return [
        candidate(url=item.get("url"), title=item.get("title"), source=item.get("engine"),
                  score=item.get("score"))
        for item in items_at(body, "results", allow_omitted=allow_omitted)
    ]


def scholarly(case, query, limit, timeout, base_url, *, provider=None):
    kind = case["kind"]
    method = {"lookup": "LookupPaper", "search": "SearchPapers", "lemma": "SearchLemmas"}[kind]
    if kind == "lookup":
        payload = {"id": case["identifier"]}
    else:
        payload = {"query": query, "limit": limit}
    if provider:
        payload["provider"] = provider
    body, receipt = request(base_url.rstrip("/") + SCHOLARLY_RPC + method, timeout,
                            payload=payload, connect=True)
    if body is not None:
        coverage = require_list(body["coverage"])
        if not coverage:
            raise ValueError("scholarly response has empty coverage")
        failed = [item for item in coverage if item.get("status") in FAILED]
        receipt["coverage"] = coverage
        receipt["partial"] = bool(failed)
        if len(failed) == len(coverage):
            receipt["status"] = failed[0]["status"] if len({item["status"] for item in failed}) == 1 else "unavailable"
    key = "lemmas" if kind == "lemma" else "papers"
    rows = [
        candidate(identifier=item.get("providerId") or item.get("id"), url=item.get("canonicalUrl"),
                  title=item.get("title"), doi=item.get("doi"), arxiv=item.get("arxivId"),
                  version=item.get("version"), publication_status=publication_status(item),
                  name=item.get("name"), statement=item.get("statement"),
                  source=item.get("source"), provider=item.get("provider"), score=item.get("score"),
                  relationship=item.get("relationship"), rank=item.get("rank"))
        for item in items_at(body, key, allow_omitted=True)
    ]
    return rows, receipt


def publication_status(item):
    if item.get("withdrawn") is True:
        return "withdrawn"
    return item.get("publicationStatus") or item.get("publication_status")


def lookup_doi(identifier):
    if ARXIV_ID.fullmatch(identifier):
        return "10.48550/arxiv." + re.sub(r"v\d+$", "", identifier)
    return identifier


def require_list(items):
    if not isinstance(items, list):
        raise ValueError("expected a result array")
    return items


def items_at(body, key, *, allow_omitted=False, empty_if_total_zero=False):
    if body is None:
        return []
    if key not in body and (allow_omitted or (empty_if_total_zero and body.get("total") == 0)):
        return []
    return require_list(body[key])


def retrieve(route, case, limit, timeout, urls):
    query = case.get("queries", {}).get(route, case["query"])
    handlers = {
        "arxiv": lambda: direct_arxiv(case, query, limit, timeout),
        "crossref": lambda: direct_crossref(case, query, limit, timeout),
        "delphi": lambda: direct_delphi(case, query, limit, timeout),
        "github": lambda: direct_github(query, limit, timeout),
        "matlas": lambda: direct_matlas(query, limit, timeout),
        "openalex": lambda: direct_openalex(case, query, limit, timeout),
        "palomar": lambda: direct_palomar(case, query, timeout),
        "palomar-index": lambda: direct_palomar(case, query, timeout, index=True),
        "semantic-scholar": lambda: direct_semantic_scholar(case, query, limit, timeout),
        "theoremsearch": lambda: direct_theoremsearch(query, limit, timeout),
        "general-web": lambda: general_web(query, limit, timeout, urls[route]),
        "searxng": lambda: searxng(query, limit, timeout, urls[route]),
        "vrooli-scholarly": lambda: scholarly(case, query, limit, timeout, urls[route]),
        "vrooli-matlas": lambda: scholarly(case, query, limit, timeout, urls[route], provider="matlas"),
    }
    start = time.monotonic()
    try:
        rows, receipt = handlers[route]()
    except (AttributeError, KeyError, TypeError, ValueError) as error:
        return [], {"status": "invalid_response", "detail": str(error),
                    "duration_ms": round((time.monotonic() - start) * 1000)}
    if receipt["status"] == "ok" and not rows:
        receipt["status"] = "partial_empty" if receipt.get("partial") else "empty"
    return rows[:limit], receipt
