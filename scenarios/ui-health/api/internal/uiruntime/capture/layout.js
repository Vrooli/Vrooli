  function selectorFor(el) {
    if (!el || !el.tagName) { return ''; }
    if (el.id) { return '#' + el.id; }
    var tag = String(el.tagName).toLowerCase();
    var testId = el.getAttribute && el.getAttribute('data-testid');
    if (testId) { return tag + '[data-testid="' + testId.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"]'; }
    var name = el.getAttribute && el.getAttribute('name');
    if (name) { return tag + '[name="' + name + '"]'; }
    var role = el.getAttribute && el.getAttribute('role');
    if (role) { return tag + '[role="' + role + '"]'; }
    var cls = el.classList && el.classList.length ? Array.prototype.slice.call(el.classList, 0, 2).join('.') : '';
    return cls ? tag + '.' + cls : tag;
  }

  function nodeIdentityFor(el) {
    var view = el && el.ownerDocument && el.ownerDocument.defaultView;
    if (!view || typeof WeakMap === 'undefined') { return ''; }
    var state = view.__uiHealthFocusCaptureState;
    if (!state) {
      var nonce = view.crypto && view.crypto.randomUUID ? view.crypto.randomUUID() : String(Date.now()) + '-' + String(Math.random()).slice(2);
      state = { nonce: nonce, next: 0, nodes: new WeakMap() };
      view.__uiHealthFocusCaptureState = state;
    }
    var identity = state.nodes.get(el);
    if (!identity) {
      identity = state.nonce + ':' + String(++state.next);
      state.nodes.set(el, identity);
    }
    return identity;
  }

  function visibleText(el) {
    var text = (el.innerText || el.textContent || '').trim();
    return text.length > 160 ? text.slice(0, 160) : text;
  }

  function inScrollContainer(el) {
    for (var parent = el.parentElement; parent; parent = parent.parentElement) {
      var style = window.getComputedStyle(parent);
      var scrollsY = /(auto|scroll|overlay)/.test(style.overflowY || '');
      var scrollsX = /(auto|scroll|overlay)/.test(style.overflowX || '');
      if ((scrollsY && parent.scrollHeight > parent.clientHeight + 1) ||
          (scrollsX && parent.scrollWidth > parent.clientWidth + 1)) { return true; }
    }
    // The document viewport is also a reachable scroll container. Without
    // this check, controls outside an ordinary page's vertical or horizontal
    // scroll range are indistinguishable from controls clipped by a fixed layout.
    var root = el.ownerDocument && el.ownerDocument.documentElement;
    var body = el.ownerDocument && el.ownerDocument.body;
    return !!(root && body && (
      Math.max(root.scrollHeight, body.scrollHeight) > window.innerHeight + 1 ||
      Math.max(root.scrollWidth, body.scrollWidth) > window.innerWidth + 1));
  }

  // Only record a competing control when the browser actually hit it and
  // the intended control is painted underneath in the same interaction layer.
  // This excludes clipped rows, label proxies and backgrounds behind modals.
  var inspectorSelector = '[data-rcl-collection-inspector] > iframe:only-child';
  function activeLayoutTarget(el) {
    return el.getClientRects().length && !el.closest('[inert],[aria-hidden="true"]');
  }
  var dialogSelector = 'dialog[open], [aria-modal="true"]';
  var controlSelector = 'button,a[href],input,select,textarea,summary,[role="button"],[role="link"],[role="tab"],[role="switch"]';
  function centerInterceptor(el, rect) {
    if (!el.matches(controlSelector) || el.closest('[inert],[aria-disabled="true"],:disabled') ||
        rect.width <= 0 || rect.height <= 0) return;
    var doc = el.ownerDocument;
    var x = rect.left + rect.width / 2, y = rect.top + rect.height / 2;
    if (!doc.elementsFromPoint || x < 0 || y < 0 || x >= doc.defaultView.innerWidth || y >= doc.defaultView.innerHeight) return;
    var stack = doc.elementsFromPoint(x, y);
    if (stack.indexOf(el) < 1 || el.contains(stack[0])) return;
    var other = stack[0].closest(controlSelector);
    if (!other || other.contains(el) || other.closest(dialogSelector) !== el.closest(dialogSelector)) return;
    return nodeKeyFor(other);
  }

  // Outer geometry is available even for sandboxed, cross-origin documents.
  // A scrolled frame can move, but it can never show more than its smallest
  // clipping ancestor at once. Ignore the current scroll offset.
  function dialogFrameHeight(el) {
    var dialog = el.closest(dialogSelector);
    if (!dialog || el.closest('[inert],[aria-hidden="true"]')) return;
    var limit = Infinity;
    for (var p = el.parentElement; p; p = p.parentElement) {
      var overflow = window.getComputedStyle(p).overflowY;
      if (/^(auto|scroll|overlay|hidden|clip)$/.test(overflow) && p.clientHeight > 0) {
        limit = Math.min(limit, p.clientHeight);
      }
      if (p === dialog) break;
    }
    return isFinite(limit) ? limit : undefined;
  }

  // Browsers exclude the placeholder from input.scrollWidth. Record only
  // its excess width, never the hint or the contents of the field.
  var hintContext;
  function placeholderOverflow(el, style) {
    if (!el.placeholder || !el.matches(':placeholder-shown') || !el.clientWidth ||
        !/^(text|search|email|tel|url|password)$/.test(el.type) || !activeLayoutTarget(el)) return;
    var hint = window.getComputedStyle(el, '::placeholder');
    if (hint.opacity === '0' || hint.visibility === 'hidden' || hint.color === 'rgba(0, 0, 0, 0)') return;
    if (hintContext === undefined) hintContext = document.createElement('canvas').getContext('2d');
    if (!hintContext || !(hint.font || style.font)) return;
    hintContext.font = hint.font || style.font;
    if ('letterSpacing' in hintContext) hintContext.letterSpacing = hint.letterSpacing === 'normal' ? '0px' : hint.letterSpacing;
    var available = el.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
    return Math.max(0, hintContext.measureText(el.placeholder).width - available);
  }

  function elementRecord(el) {
    var rect = el.getBoundingClientRect();
    var style = window.getComputedStyle(el);
    var tag = String(el.tagName || '').toLowerCase();
    var role = el.getAttribute('role') || '';
    if (!role && /^h[1-6]$/.test(tag)) { role = 'heading'; }
    if (!role && tag === 'a') { role = 'link'; }
    var tabIndexRaw = el.getAttribute('tabindex');
    var tabIndex = tabIndexRaw === null ? -1 : Number(tabIndexRaw);
    var interactive = /^(a|button|input|select|textarea|summary)$/.test(tag) ||
      /^(button|link|checkbox|combobox|menuitem|radio|searchbox|slider|switch|tab|textbox)$/.test(role) ||
      el.isContentEditable || tabIndex >= 0;
    return {
      selector: selectorFor(el),
      nodeKey: nodeKeyFor(el),
      nodeIdentity: nodeIdentityFor(el),
      parentSelector: selectorFor(el.parentElement),
      tag: tag,
      role: role,
      nodeType: 'element',
      type: el.getAttribute('type') || '',
      text: visibleText(el),
      placeholderOverflowPx: tag === 'input' ? placeholderOverflow(el, style) : undefined,
      interactive: !!interactive,
      dialogFrameHeight: tag === 'iframe' ? dialogFrameHeight(el) : undefined,
      inspectorFrameHeight: tag === 'iframe' && el.matches(inspectorSelector) &&
        activeLayoutTarget(el) ? el.parentElement.clientHeight : undefined,
      centerInterceptedBy: interactive ? centerInterceptor(el, rect) : undefined,
      disabled: typeof el.matches === 'function' && el.matches(':disabled'),
      contentEditable: !!el.isContentEditable,
      rect: { x: rect.x, y: rect.y, width: rect.width, height: rect.height },
      clientWidth: el.clientWidth,
      clientHeight: el.clientHeight,
      scrollWidth: el.scrollWidth,
      scrollHeight: el.scrollHeight,
      fontSize: parseFloat(style.fontSize) || 0,
      color: style.color,
      backgroundColor: style.backgroundColor,
      fontFamily: style.fontFamily,
      position: style.position,
      overflowX: style.overflowX,
      overflowY: style.overflowY,
      textOverflow: style.textOverflow,
      whiteSpace: style.whiteSpace,
      pointerEvents: style.pointerEvents,
      visibility: style.visibility,
      display: style.display,
      opacity: parseFloat(style.opacity || '1'),
      ariaModal: el.getAttribute('aria-modal') === 'true',
      inScrollContainer: inScrollContainer(el)
    };
  }

  function collectElements(doc) {
    var selector = [
      'a[href]', 'button', 'input', 'select', 'textarea', 'summary',
      '[role]', '[tabindex]', '[contenteditable="true"]',
      'p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'label', 'span', 'div'
    ].join(',');
    // A portal often follows thousands of background rows in DOM order.
    // Preserve the bounded capture while giving open dialog controls priority.
    var nodes = new Set();
    function take(list) {
      for (var i = 0; i < list.length && nodes.size < 250; i++) nodes.add(list[i]);
    }
    var dialogs = doc.querySelectorAll(dialogSelector);
    for (var i = dialogs.length - 1; i >= 0 && nodes.size < 250; i--) {
      var dialog = dialogs[i];
      if (!activeLayoutTarget(dialog)) continue;
      nodes.add(dialog);
      take(dialog.querySelectorAll('iframe'));
      take(dialog.querySelectorAll(controlSelector));
    }
    // Standalone collection inspectors can follow hundreds of rows. Preserve
    // dialog priority and sample the outer frame without entering its document.
    if (nodes.size < 250) {
      var frames = doc.querySelectorAll(inspectorSelector);
      for (var j = 0; j < frames.length && nodes.size < 250; j++) {
        if (activeLayoutTarget(frames[j])) nodes.add(frames[j]);
      }
    }
    if (nodes.size < 250) take(doc.querySelectorAll(selector));
    return Array.from(nodes, elementRecord);
  }

  // Keep a compact computed-style census beside each page's detailed records.
  // The page census can be aggregated across served routes by the UX critic to
  // identify inconsistent button, footer, heading and spacing patterns.
  function computedPatternCensus(doc) {
    var counts = Object.create(null);
    var tokenizedProperties = Object.create(null);
    var propertySelectors = Object.create(null);
    var sourceRuleCache = null;
    var propertyAliases = {
      height: ['height', 'min-height', 'max-height'],
      'border-radius': ['border-radius'],
      'font-size': ['font-size', 'font'],
      'background-color': ['background-color', 'background'],
      color: ['color'],
      gap: ['gap', 'row-gap', 'column-gap'],
      padding: ['padding', 'padding-top', 'padding-right', 'padding-bottom', 'padding-left'],
      margin: ['margin', 'margin-top', 'margin-right', 'margin-bottom', 'margin-left']
    };
    function add(key) { if (key) { counts[key] = (counts[key] || 0) + 1; } }
    function recordTokenizedProperties(element, pattern) {
      var sourceRules = tokenizedSourceRules(doc);
      var tokenized = Object.create(null);
      var literal = Object.create(null);
      var selectors = Object.create(null);
      sourceRules.forEach(function (rule) {
        try {
          if (!element.matches(rule.selector)) { return; }
          Object.keys(rule.properties).forEach(function (property) {
            Object.keys(propertyAliases).forEach(function (measured) {
              if (propertyAliases[measured].indexOf(property) !== -1) {
                if (!selectors[measured]) { selectors[measured] = []; }
                if (selectors[measured].indexOf(rule.selector) === -1 && selectors[measured].length < 4) { selectors[measured].push(rule.selector); }
                if (rule.properties[property]) { tokenized[measured] = true; }
                else { literal[measured] = true; }
              }
            });
          });
        } catch (e) {}
      });
      var inline = element.style;
      if (inline) {
        Object.keys(propertyAliases).forEach(function (measured) {
          propertyAliases[measured].forEach(function (property) {
            var value = inline.getPropertyValue(property);
            if (!value) { return; }
            if (!selectors[measured]) { selectors[measured] = []; }
            if (selectors[measured].indexOf('<inline style>') === -1 && selectors[measured].length < 4) { selectors[measured].push('<inline style>'); }
            if (/var\(\s*--[\w-]+/.test(value)) { tokenized[measured] = true; }
            else { literal[measured] = true; }
          });
        });
      }
      if (!propertySelectors[pattern]) { propertySelectors[pattern] = Object.create(null); }
      Object.keys(selectors).forEach(function (property) { propertySelectors[pattern][property] = selectors[property]; });
      Object.keys(tokenized).forEach(function (property) { if (literal[property]) { delete tokenized[property]; } });
      if (Object.keys(tokenized).length === 0) { return; }
      if (!tokenizedProperties[pattern]) { tokenizedProperties[pattern] = Object.create(null); }
      Object.keys(tokenized).forEach(function (property) {
        tokenizedProperties[pattern][property] = (tokenizedProperties[pattern][property] || 0) + 1;
      });
    }
    function tokenizedSourceRules(doc) {
      if (sourceRuleCache) { return sourceRuleCache; }
      var rules = [];
      var visited = 0;
      function collect(ruleList) {
        if (!ruleList) { return; }
        for (var i = 0; i < ruleList.length && visited < 20000; i++) {
          var rule = ruleList[i];
          visited++;
          try {
            if (rule.cssRules) {
              if (rule.constructor && rule.constructor.name === 'CSSMediaRule' && !doc.defaultView.matchMedia(rule.conditionText).matches) { continue; }
              if (rule.constructor && rule.constructor.name === 'CSSSupportsRule' && !doc.defaultView.CSS.supports(rule.conditionText)) { continue; }
              collect(rule.cssRules);
            } else if (rule.styleSheet) {
              collect(rule.styleSheet.cssRules);
            }
            if (!rule.selectorText || !rule.style) { continue; }
            var properties = Object.create(null);
            for (var j = 0; j < rule.style.length; j++) {
              var property = rule.style[j];
              if (property && Object.keys(propertyAliases).some(function (measured) { return propertyAliases[measured].indexOf(property) !== -1; })) {
                properties[property] = /var\(\s*--[\w-]+/.test(rule.style.getPropertyValue(property));
              }
            }
            if (Object.keys(properties).length > 0) { rules.push({ selector: rule.selectorText, properties: properties }); }
          } catch (e) {}
        }
      }
      var styleSheets = Array.prototype.slice.call(doc.styleSheets || []);
      if (doc.adoptedStyleSheets) { styleSheets = styleSheets.concat(Array.prototype.slice.call(doc.adoptedStyleSheets)); }
      styleSheets.forEach(function (sheet) { try { collect(sheet.cssRules); } catch (e) {} });
      sourceRuleCache = rules;
      return rules;
    }
    function bucket(n) { return Math.round(n / 4) * 4; }
    var buttons = Array.prototype.slice.call(doc.querySelectorAll('button,[role="button"]'), 0, 200);
    buttons.forEach(function (el) {
      var s = doc.defaultView.getComputedStyle(el);
      var pattern = 'button:' + [s.height, s.borderRadius, s.fontSize, s.fontWeight, s.backgroundColor, s.color].join('|');
      add(pattern);
      recordTokenizedProperties(el, pattern);
    });
    var headings = Array.prototype.slice.call(doc.querySelectorAll('h1,h2,h3,[role="heading"]'), 0, 100);
    headings.forEach(function (el) {
      var s = doc.defaultView.getComputedStyle(el);
      var pattern = 'heading:' + [el.tagName.toLowerCase(), s.fontSize, s.fontWeight, s.lineHeight, s.color].join('|');
      add(pattern);
      recordTokenizedProperties(el, pattern);
    });
    Array.prototype.slice.call(doc.querySelectorAll('footer,[role="contentinfo"],[data-rcl-bottom-nav]'), 0, 30).forEach(function (el) {
      var s = doc.defaultView.getComputedStyle(el);
      var pattern = 'footer:' + [el.tagName.toLowerCase(), s.position, s.display, s.flexWrap, s.backgroundColor].join('|');
      add(pattern);
      recordTokenizedProperties(el, pattern);
    });
    Array.prototype.slice.call(doc.querySelectorAll('main,section,article, [class*="gap-"], [class*="space-"]'), 0, 250).forEach(function (el) {
      var s = doc.defaultView.getComputedStyle(el);
      var pattern = 'spacing:' + [bucket(parseFloat(s.gap) || 0), bucket(parseFloat(s.padding) || 0), bucket(parseFloat(s.margin) || 0)].join('|');
      add(pattern);
      recordTokenizedProperties(el, pattern);
    });
    return { patterns: counts, tokenizedProperties: tokenizedProperties, propertySelectors: propertySelectors };
  }

  // Shell readiness only proves the iframe booted. Semantic surfaces are
  // collected separately so adopted experience contracts can validate
  // functional lifecycle without treating every DOM primitive as a surface.
  function experienceSurfaces(doc) {
    return Array.prototype.slice.call(doc.querySelectorAll('[data-experience-surface]')).map(function (el) {
      var rect = el.getBoundingClientRect();
      var style = window.getComputedStyle(el);
      return {
        id: el.getAttribute('data-experience-surface') || '',
        state: el.getAttribute('data-experience-state') || '',
        visible: !!(rect.width || rect.height) && style.display !== 'none' && style.visibility !== 'hidden',
        role: el.getAttribute('role') || ''
      };
    });
  }

  function tokenValues(doc) {
    var values = [];
    var seen = Object.create(null);
    var visitedRules = 0;
    var maxRules = 10000;
    var maxTokens = 2048;
    function addToken(raw) {
      if (!raw || values.length >= maxTokens) { return; }
      var value = String(raw).trim();
      if (!value || value.length > 256 || seen[value]) { return; }
      seen[value] = true;
      values.push(value);
    }
    function addFontFamily(raw) {
      var family = String(raw || '').trim().replace(/^["']|["']$/g, '');
      if (family) { addToken(family); }
    }
    function collectRules(rules) {
      for (var ri = 0; ri < rules.length && visitedRules < maxRules && values.length < maxTokens; ri++) {
        visitedRules++;
        var rule = rules[ri];
        try {
          if (rule.style) {
            for (var si = 0; si < rule.style.length; si++) {
              var property = rule.style[si];
              if (property && property.indexOf('--') === 0) {
                addToken(rule.style.getPropertyValue(property));
              }
            }
            if (rule.type === 5 || (typeof CSSRule !== 'undefined' && rule.type === CSSRule.FONT_FACE_RULE)) {
              addFontFamily(rule.style.getPropertyValue('font-family'));
            }
          }
        } catch (e) {}
        try {
          if (rule.styleSheet && rule.styleSheet.cssRules) { collectRules(rule.styleSheet.cssRules); }
          if (rule.cssRules) { collectRules(rule.cssRules); }
        } catch (e) {}
      }
    }
    // Root computed custom properties cover active theme variables and
    // var() substitutions. Stylesheet declarations also cover scoped themes
    // (for example a scenario's dark surface class) and @font-face families
    // that are never bound on :root.
    try {
      var style = window.getComputedStyle(doc.documentElement);
      for (var i = 0; i < style.length; i++) {
        var name = style[i];
        if (name && name.indexOf('--') === 0) {
          addToken(style.getPropertyValue(name));
        }
      }
    } catch (e) {}
    var sheets = [];
    try {
      for (var si = 0; si < doc.styleSheets.length; si++) { sheets.push(doc.styleSheets[si]); }
    } catch (e) {}
    try {
      if (doc.adoptedStyleSheets) {
        for (var ai = 0; ai < doc.adoptedStyleSheets.length; ai++) { sheets.push(doc.adoptedStyleSheets[ai]); }
      }
    } catch (e) {}
    for (var bi = 0; bi < sheets.length; bi++) {
      try { collectRules(sheets[bi].cssRules); } catch (e) {}
    }
    return values;
  }

  // Census token values are separate from the token evidence consumed by the
  // per-element fallback validator, whose token vocabulary is intentionally
  // conservative to avoid turning every literal computed style into a warning.
  function censusTokenValues(doc) {
    var values = [];
    var names = Object.create(null);
    try {
      var visitedRules = 0;
      var maxRules = 10000;
      var maxTokens = 512;
      function collect(rules) {
        for (var ri = 0; ri < rules.length && visitedRules < maxRules && Object.keys(names).length < maxTokens; ri++) {
          visitedRules++;
          var rule = rules[ri];
          if (rule.style) {
            for (var si = 0; si < rule.style.length; si++) {
              var property = rule.style[si];
              if (property && property.indexOf('--') === 0) { names[property] = true; }
            }
          }
          if (rule.cssRules) { collect(rule.cssRules); }
        }
      }
      for (var sheetIndex = 0; sheetIndex < doc.styleSheets.length; sheetIndex++) {
        try { collect(doc.styleSheets[sheetIndex].cssRules); } catch (e) {}
      }
      var rootStyle = doc.defaultView.getComputedStyle(doc.documentElement);
      Object.keys(names).sort().slice(0, maxTokens).forEach(function (name) {
        var value = rootStyle.getPropertyValue(name).trim();
        if (value && value.length <= 128 && values.indexOf(value) === -1) { values.push(value); }
      });
    } catch (e) {}
    return values;
  }

  function metaContent(doc, name) {
    try {
      var el = doc.querySelector('meta[name="' + name + '"]');
      return el ? (el.getAttribute('content') || '').trim() : '';
    } catch (e) {
      return '';
    }
  }

  function readSafeAreaInsets(doc) {
    var win = doc.defaultView || window;
    var probe = doc.createElement('div');
    probe.style.cssText = [
      'position:fixed',
      'left:0',
      'top:0',
      'visibility:hidden',
      'pointer-events:none',
      'padding-top:env(safe-area-inset-top)',
      'padding-right:env(safe-area-inset-right)',
      'padding-bottom:env(safe-area-inset-bottom)',
      'padding-left:env(safe-area-inset-left)'
    ].join(';');
    (doc.body || doc.documentElement).appendChild(probe);
    var style = win.getComputedStyle(probe);
    var out = {
      top: parseFloat(style.paddingTop) || 0,
      right: parseFloat(style.paddingRight) || 0,
      bottom: parseFloat(style.paddingBottom) || 0,
      left: parseFloat(style.paddingLeft) || 0
    };
    // Preserve hardware env() separately: a host viewport can stop above the
    // physical bottom, where the library correctly resolves no internal inset.
    out.raw = { top: out.top, right: out.right, bottom: out.bottom, left: out.left };
    probe.style.paddingBottom = 'var(--rcl-safe-bottom, env(safe-area-inset-bottom, 0px))';
    out.bottom = parseFloat(win.getComputedStyle(probe).paddingBottom) || 0;
    probe.remove();
    return out;
  }

  function opaqueBackground(el, win) {
    if (!el) { return ''; }
    var color = win.getComputedStyle(el).backgroundColor;
    var rgb = color.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)(?:,\s*([\d.]+))?\)$/);
    if (!rgb || (rgb[4] !== undefined && Number(rgb[4]) !== 1)) { return ''; }
    return '#' + [rgb[1], rgb[2], rgb[3]].map(function (n) { return Number(n).toString(16).padStart(2, '0'); }).join('');
  }

  function declaredChrome(doc) {
    var themeColor = metaContent(doc, 'theme-color');
    var statusStyle = metaContent(doc, 'apple-mobile-web-app-status-bar-style');
    var statusBarColor = themeColor;
    if (statusStyle === 'black') { statusBarColor = '#000000'; }
    // Top chrome and bottom navigation can legitimately be different colors.
    // Compare pixels to the semantic edge owner, not to pixels sampled from
    // that same strip. Drawer/sheet ownership takes precedence over navigation.
    var bottomOwner = doc.querySelector('[data-rcl-full-page-drawer][data-state="open"] .rcl-full-page-drawer__panel, [data-rcl-bottom-sheet][data-state="open"] .rcl-bottom-sheet__panel, [data-rcl-responsive-dialog][data-state="open"] .rcl-responsive-dialog__panel') || doc.querySelector('[data-rcl-bottom-nav]');
    var bottomColor = opaqueBackground(bottomOwner, doc.defaultView || window);
    return {
      safeAreaColors: bottomColor ? { bottom: bottomColor } : {},
      themeColor: themeColor,
      statusBarColor: statusBarColor,
      safeAreaColor: themeColor,
      statusBarStyle: statusStyle
    };
  }

  function resourceType(entry) {
    if (entry.initiatorType) { return entry.initiatorType; }
    var name = entry.name || '';
    if (/\.(png|jpe?g|gif|webp|svg|ico)(\?|$)/i.test(name)) { return 'image'; }
    if (/\.(css)(\?|$)/i.test(name)) { return 'stylesheet'; }
    if (/\.(woff2?|ttf|otf)(\?|$)/i.test(name)) { return 'font'; }
    return 'resource';
  }

  var doc = candidateDocument();
  var root = doc.documentElement;
  var viewport = {
    width: window.innerWidth || root.clientWidth || 0,
    height: window.innerHeight || root.clientHeight || 0,
    deviceScaleFactor: window.devicePixelRatio || 1,
    visualViewportWidth: window.visualViewport ? window.visualViewport.width : 0,
    visualViewportHeight: window.visualViewport ? window.visualViewport.height : 0,
    visualViewportScale: window.visualViewport ? window.visualViewport.scale : 0
  };
  var patternCensus = computedPatternCensus(doc);
  var layout = {
    // A passive page capture measures geometry. Token changes and overlay
    // close actions need their own paired evidence before claiming a probe.
    renderedInvariantProbe: viewport.width === 360 ? 'viewport_360_no_horizontal_overflow' : false,
    capture: { kind: "browser_viewport", nativeScreen: false },
    viewport: viewport,
    document: documentGeometry(doc),
    chrome: declaredChrome(doc),
    safeArea: readSafeAreaInsets(doc),
    tokens: tokenValues(doc),
    censusTokens: censusTokenValues(doc),
    elements: collectElements(doc),
    patternCensus: patternCensus.patterns,
    tokenizedPatternProperties: patternCensus.tokenizedProperties,
    patternPropertySelectors: patternCensus.propertySelectors,
    experienceSurfaces: experienceSurfaces(doc)
  };
  var network = [];
  try {
    network = performance.getEntriesByType('resource').slice(-200).map(function (entry) {
      return {
        url: entry.name || '',
        method: 'GET',
        resourceType: resourceType(entry),
        status: 0,
        errorText: ''
      };
    });
  } catch (e) {}
  return {
    domHtml: root ? root.outerHTML : '',
    layout: layout,
    capture: { kind: "browser_viewport", nativeScreen: false },
    viewport: viewport,
    network: network
  };
