from functools import partial
import hashlib
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import sys
from threading import Thread
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from checks.keyboard_navigation import inspect_epub_keyboard


class QuietHandler(SimpleHTTPRequestHandler):
    def log_message(self, *_args):
        pass


class KeyboardNavigationTests(unittest.TestCase):
    def test_reader_keyboard_contract_passes_clean_and_rejects_unfocusable_next(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            epub = root / "fixture.epub"
            with zipfile.ZipFile(epub, "w") as archive:
                archive.writestr("mimetype", "application/epub+zip", compress_type=zipfile.ZIP_STORED)
                archive.writestr("EPUB/content.xhtml", "<html><body>Fixture book</body></html>")
            digest = hashlib.sha256(epub.read_bytes()).hexdigest()
            for name, keyboardable in (("clean", True), ("seeded", False)):
                with self.subTest(fixture=name):
                    folder = root / name
                    folder.mkdir()
                    tab_index = "" if keyboardable else ' tabindex="-1"'
                    (folder / "reader.html").write_text(f'''<!doctype html><html><body>
<button id="previous" disabled>Previous page</button><button id="next"{tab_index}>Next page</button>
<output id="position" aria-live="polite">Page 1 of 12</output><div id="reader" data-epub-sha256="{digest}"></div>
<script>window.ready=Promise.resolve();let n=1;document.querySelector('#next').onclick=()=>{{n=Math.min(12,n+1);paint()}};
document.querySelector('#previous').onclick=()=>{{n=Math.max(1,n-1);paint()}};
function paint(){{document.querySelector('#position').textContent=`Page ${{n}} of 12`;
document.querySelector('#previous').disabled=n===1;document.querySelector('#next').disabled=n===12}}</script>
</body></html>''', encoding="utf-8")
                    handler = partial(QuietHandler, directory=str(folder))
                    with ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
                        thread = Thread(target=server.serve_forever, daemon=True)
                        thread.start()
                        try:
                            url = f"http://127.0.0.1:{server.server_port}/reader.html"
                            if keyboardable:
                                result = inspect_epub_keyboard(epub, url, 12)
                                self.assertEqual(result["forward_pages"], list(range(2, 9)))
                                self.assertEqual(result["reverse_pages"], [7])
                                self.assertTrue(result["live_region_verified"])
                            else:
                                with self.assertRaisesRegex(ValueError, "not keyboard reachable"):
                                    inspect_epub_keyboard(epub, url, 12)
                        finally:
                            server.shutdown()
                            thread.join()


if __name__ == "__main__":
    unittest.main()
