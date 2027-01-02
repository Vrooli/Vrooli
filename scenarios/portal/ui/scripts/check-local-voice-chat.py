"""Run via TestLocalVoiceChatBrowser with an isolated Portal Connect server."""
import os
import sys
from urllib.parse import urlsplit

from spoken_fixture import spoken_page


def check(port, server):
    assert urlsplit(server).hostname == "127.0.0.1"
    profile = os.getenv("PORTAL_TEST_WEBKIT_PROFILE")
    with spoken_page(("ask-portal", "send-message"), webkit_profile=profile) as page:
        operations = []
        answers = []

        def local_chat(route):
            request = route.request
            path = urlsplit(request.url).path
            method = path.rsplit("/", 1)[-1]
            if request.method == "GET" or "/portal/voice/" in path:
                route.continue_()
            elif method in ("ListChats", "UpdateChat", "GetTree", "SendMessage", "StreamCompletion"):
                operations.append(method)
                if method == "SendMessage":
                    assert request.post_data_json["model"] == "gateway/local"
                if method == "StreamCompletion":
                    body = request.post_data_buffer
                    assert b"gateway/local" in body and b"gateway/cloud" not in body and b"gateway/auto" not in body
                response = route.fetch(url=server + path, timeout=100000, max_redirects=0)
                if method == "GetTree":
                    answers.extend(m for m in response.json().get("messages", [])
                                   if m.get("role", "").endswith("ASSISTANT"))
                route.fulfill(response=response)
            else:
                route.fulfill(content_type="application/json", body="{}")

        page.context.route("**/*", local_chat)
        page.goto(f"http://localhost:{int(port)}/")
        page.get_by_text("Local voice check", exact=True).first.wait_for(state="attached")
        # Persist a hosted preference without dispatching a hosted request.
        model = page.get_by_test_id("chat-model-select")
        for label in ("Gateway · Cloud only", "Gateway · Local only"):
            if not model.is_visible():
                page.locator(".chat-mobile-switcher button").last.click()
            model.click()
            with page.expect_response(lambda r: r.url.endswith("/UpdateChat") and r.ok):
                page.get_by_role("option", name=label, exact=True).click()
            page.reload()
            page.wait_for_function("label => document.querySelector('[data-testid=chat-model-select]')?.textContent.includes(label)", arg=label)
        assert operations.count("UpdateChat") == 2 and "SendMessage" not in operations
        page.get_by_role("button", name="Voice input", exact=True).wait_for()
        if profile:
            page.get_by_role("button", name="Voice input", exact=True).tap()
        else:
            page.wait_for_function("typeof window.invokeVoice === 'function'")
            page.evaluate("window.invokeVoice()")
        page.wait_for_function("captures === 1", timeout=8000)
        page.wait_for_function("document.querySelector('[data-testid=chat-composer-input]').value.toLowerCase().includes('hello')", timeout=30000)
        page.wait_for_function("captures === 2", timeout=15000)
        assert "SendMessage" not in operations
        for _ in range(500):
            if answers:
                break
            page.wait_for_timeout(200)
        assert answers and operations.count("StreamCompletion") == operations.count("SendMessage") == 1, operations
        page.get_by_test_id("chat-composer-input").wait_for()
        assert answers[-1]["content"].strip()
        page.get_by_test_id("chat-message-" + answers[-1]["id"]).wait_for(state="visible")


if __name__ == "__main__":
    check(*sys.argv[1:])
