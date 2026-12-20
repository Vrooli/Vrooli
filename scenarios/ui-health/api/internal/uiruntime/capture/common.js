  function candidateDocument() {
    var frame = document.querySelector('#ui-smoke-frame');
    if (frame) {
      try {
        if (frame.contentDocument && frame.contentDocument.documentElement) {
          return frame.contentDocument;
        }
      } catch (e) {}
    }
    return document;
  }

  function nodeKeyFor(el) {
    if (!el || !el.tagName) { return ''; }
    if (el.id) { return '#' + el.id; }
    var testId = el.getAttribute && el.getAttribute('data-testid');
    if (testId) { return '[data-testid="' + testId.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"]'; }
    var path = [];
    for (var cur = el; cur && cur.nodeType === 1; cur = cur.parentElement) {
      var part = String(cur.tagName).toLowerCase();
      var count = 0;
      for (var sibling = cur; sibling; sibling = sibling.previousElementSibling) {
        if (sibling.tagName === cur.tagName) { count++; }
      }
      if (count > 1) { part += ':nth-of-type(' + count + ')'; }
      path.unshift(part);
      if (cur.id) { path[0] = '#' + cur.id; break; }
    }
    return path.join(' > ');
  }
