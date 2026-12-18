"""Verify the two-turn Portal voice command with a local intercepted chat sink."""
import sys
from urllib.parse import urlsplit
from spoken_fixture import spoken_page


def check(port: int, confirm: bool):
    with spoken_page(("browser-task", "confirm-browser-task" if confirm else "stop-listening")) as page:
        sends = []

        def chat_sink(route):
            path = urlsplit(route.request.url).path
            method = path.rsplit("/", 1)[-1]
            if method == "ListChats":
                route.fulfill(json={"chats": [{"id": "probe", "title": "Probe", "mode": "CHAT_MODE_AGENT"}]})
            elif method in ("GetTree", "ListAgentAdmissions"):
                route.fulfill(content_type="application/json", body="{}")
            elif method == "SendMessage":
                sends.append(route.request.post_data_json)
                route.fulfill(status=409, json={"code": "aborted", "message": "Test sink"})
            elif route.request.method == "GET" or "/portal/voice/" in path:
                route.continue_()
            else:
                route.fulfill(content_type="application/json", body="{}")

        page.context.route("**/*", chat_sink)
        page.goto(f"http://localhost:{port}/")
        page.get_by_role("button", name="Voice input", exact=True).wait_for()
        page.wait_for_function("typeof window.invokeVoice === 'function'")
        page.get_by_text("Probe", exact=True).first.wait_for(state="attached")
        page.get_by_text("Checking earlier agent tasks", exact=False).wait_for(state="hidden")
        page.evaluate("window.invokeVoice()")
        page.wait_for_function("captures === 2", timeout=30000)
        assert not sends
        staged = page.get_by_test_id("chat-composer-input").input_value()
        assert staged.lower().startswith("browser task") and "hello" in staged.lower(), staged
        page.get_by_role("button", name="Voice input", exact=True).wait_for(timeout=30000)
        page.wait_for_timeout(500)
        if confirm:
            assert len(sends) == 1 and sends[0]["chatId"] == "probe" and sends[0]["content"] == staged, sends
        else:
            assert not sends and page.get_by_test_id("chat-composer-input").input_value() == staged
        print("Confirmed once" if confirm else "Cancelled with draft intact")


if __name__ == "__main__":
    for confirm in (False, True):
        check(int(sys.argv[1]), confirm)
