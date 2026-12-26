import sys
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from package_book import print_locator_labels


class PrintLocatorRangeTests(unittest.TestCase):
    def test_stale_range_is_recomputed_from_current_anchor_pages(self):
        links = [('interior.html#22', '18–20'), ('interior.html#26', '21')]
        with patch('package_book.pdf_contents_links', return_value=links):
            self.assertEqual(
                print_locator_labels(Path('interior.pdf'), {'chapter-1': 22, 'chapter-2': 26}),
                {'chapter-1': '22–25', 'chapter-2': '26'},
            )
