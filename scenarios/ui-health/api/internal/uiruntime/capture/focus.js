  var doc = candidateDocument();
  var el = doc.activeElement;
  if (!el || !el.tagName || el === doc.body || el === doc.documentElement) {
    return { keyboardFocus: { focused: false } };
  }
  var rect = el.getBoundingClientRect();
  var view = doc.defaultView;
  var style = view.getComputedStyle(el);
  function isFullyVisible() {
    if (style.display === 'none' || style.visibility === 'hidden' || Number(style.opacity || '1') <= 0 || !el.getClientRects().length) { return false; }
    var left = 0, top = 0, right = view.innerWidth, bottom = view.innerHeight;
    for (var parent = el.parentElement; parent; parent = parent.parentElement) {
      var parentStyle = view.getComputedStyle(parent);
      var clipX = /(hidden|clip|auto|scroll)/.test(parentStyle.overflowX || '');
      var clipY = /(hidden|clip|auto|scroll)/.test(parentStyle.overflowY || '');
      if (!clipX && !clipY) { continue; }
      var bounds = parent.getBoundingClientRect();
      if (clipX) { left = Math.max(left, bounds.left); right = Math.min(right, bounds.right); }
      if (clipY) { top = Math.max(top, bounds.top); bottom = Math.min(bottom, bounds.bottom); }
    }
    return rect.width > 0 && rect.height > 0 && rect.left >= left && rect.top >= top && rect.right <= right && rect.bottom <= bottom;
  }
  var state = view && view.__uiHealthFocusCaptureState;
  var nodeIdentity = state && state.nodes ? state.nodes.get(el) || '' : '';
  return { keyboardFocus: {
    focused: true,
    focusVisible: !!(el.matches && el.matches(':focus-visible')),
    nodeKey: nodeKeyFor(el),
    nodeIdentity: nodeIdentity,
    visible: isFullyVisible(),
    rect: { x: rect.x, y: rect.y, width: rect.width, height: rect.height }
  } };
