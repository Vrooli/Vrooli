// Installed in the current frames and future documents for one recording.
// A Playwright binding supplies the actual frame and acknowledges each action.
(function () {
  'use strict';
  if (window.__vrooli_recording_ready) return;
  try {
  var BINDING_NAME = __INJECTED_BINDING_NAME__;

  // VERIFICATION MARKERS - Set immediately on execution
  // These allow Node.js to verify script injection worked
  window.__vrooli_recording_script_loaded = true;
  window.__vrooli_recording_script_load_time = Date.now();
  window.__vrooli_recording_script_version = '__RECORDING_VERSION__';
  window.__vrooli_recording_script_context = 'MAIN'; // Proves we're in MAIN context

  // TELEMETRY - Track event flow for diagnostics
  // These counters help identify where events are being lost
  window.__vrooli_recording_telemetry = {
    eventsDetected: 0,       // DOM event handler fired (e.g., handleClick)
    eventsCaptured: 0,       // captureAction called (passed isActive check)
    eventsSent: 0,           // sendEvent called
    eventsSendSuccess: 0,    // binding acknowledged
    eventsSendFailed: 0,     // delivery failed
    eventsQueued: 0,         // events added to queue (when send fails)
    eventsDequeued: 0,       // events successfully sent from queue
    lastEventAt: null,       // timestamp of last event
    lastEventType: null,     // type of last event (click, input, etc.)
    lastError: null,         // last error message
  };

  // ============================================================================
  // Pending input is kept in this document only. The driver owns recovery
  // as soon as it receives the event. No website storage or requests.
  var EVENT_QUEUE_MAX_SIZE = 100;
  var EVENT_QUEUE_RETRY_INTERVAL_MS = 1000;
  var eventQueue = [];
  var queueRetryTimer = null;
  var captureFailure = null;

  function eventIdentity() {
    var bytes = crypto.getRandomValues(new Uint8Array(16));
    bytes[6] = (bytes[6] & 15) | 64;
    bytes[8] = (bytes[8] & 63) | 128;
    var hex = Array.from(bytes, function (byte) { return byte.toString(16).padStart(2, '0'); }).join('');
    return hex.slice(0,8)+'-'+hex.slice(8,12)+'-'+hex.slice(12,16)+'-'+hex.slice(16,20)+'-'+hex.slice(20);
  }

  function retryPending() {
    if (!queueRetryTimer && eventQueue.length) {
      queueRetryTimer = setTimeout(function () {
        queueRetryTimer = null;
        processEventQueue().catch(function () {});
      }, EVENT_QUEUE_RETRY_INTERVAL_MS);
    }
  }

  function deliverPending(item) {
    if (item.delivery) return item.delivery;
    item.delivery = (async function () {
      window.__vrooli_recording_telemetry.eventsSent++;
      if (await window[BINDING_NAME](item.data) !== item.data.id) throw new Error('Missing recording receipt');
      var index = eventQueue.indexOf(item);
      if (index >= 0) eventQueue.splice(index, 1);
      window.__vrooli_recording_telemetry.eventsSendSuccess++;
      window.__vrooli_recording_telemetry.eventsDequeued++;
    })().catch(function () {
      window.__vrooli_recording_telemetry.eventsSendFailed++;
      window.__vrooli_recording_telemetry.lastError = 'Delivery pending';
      retryPending();
      throw new Error('Recording delivery pending');
    }).finally(function () { delete item.delivery; });
    return item.delivery;
  }

  function processEventQueue() {
    return Promise.all(eventQueue.map(deliverPending));
  }

  window.__vrooli_recording_getQueueStatus = function () {
    return {
      queueSize: eventQueue.length, maxSize: EVENT_QUEUE_MAX_SIZE,
      retryTimerActive: !!queueRetryTimer, error: captureFailure,
      oldestEventAge: eventQueue.length ? Date.now() - eventQueue[0].savedAt : null,
    };
  };

  // Track all registered event listeners for cleanup
  // This enables safe re-initialization without listener accumulation
  var registeredListeners = [];

  /**
   * Add an event listener with tracking for cleanup.
   * Use this instead of addEventListener to enable cleanup on re-injection.
   */
  function addTrackedListener(target, event, handler, options) {
    target.addEventListener(event, handler, options);
    registeredListeners.push({ target: target, event: event, handler: handler, options: options });
  }

  function sendEvent(eventData) {
    eventData.id = eventIdentity();
    eventData.recordingId = sessionId;
    var item = { data: eventData, savedAt: Date.now() };
    eventQueue.push(item);
    window.__vrooli_recording_telemetry.eventsQueued++;
    // Keep the event that crossed capacity in one reserved slot, then halt
    // capture explicitly. Never evict an unacknowledged observation.
    if (eventQueue.length > EVENT_QUEUE_MAX_SIZE) {
      isActive = false;
      captureFailure = 'Recording capture stopped because delivery capacity was exceeded';
      window.__vrooli_recording_telemetry.lastError = captureFailure;
    }
    // Dispatch before navigation can destroy this document. The driver owns
    // ordered commitment; this bounded queue retains each independent receipt.
    deliverPending(item).catch(function () {});
  }


  // Capture starts only after the owning pipeline acknowledges activation.
  var isActive = false;
  var sessionId = null;


  // ============================================================================
  // SECTION 2: Configuration (injected from selector-config.ts)
  // ============================================================================

  var SHARED_CONFIG = __INJECTED_CONFIG__;

  // Flatten config for easier access
  var CONFIG = {
    // Debounce timings
    INPUT_DEBOUNCE_MS: SHARED_CONFIG.RECORDING_DEBOUNCE.input,
    SCROLL_DEBOUNCE_MS: SHARED_CONFIG.RECORDING_DEBOUNCE.scroll,
    RESIZE_DEBOUNCE_MS: SHARED_CONFIG.RECORDING_DEBOUNCE.resize,
    HOVER_DEBOUNCE_MS: SHARED_CONFIG.RECORDING_DEBOUNCE.hover || 200,

    // Limits
    MAX_TEXT_LENGTH: SHARED_CONFIG.SELECTOR_DEFAULTS.maxTextLength,
    MAX_SELECTOR_DEPTH: SHARED_CONFIG.SELECTOR_DEFAULTS.maxCssDepth,

    // Patterns from shared config
    UNSTABLE_CLASS_PATTERNS: SHARED_CONFIG.UNSTABLE_CLASS_PATTERNS,
    DYNAMIC_ID_PATTERNS: SHARED_CONFIG.DYNAMIC_ID_PATTERNS,
    SEMANTIC_CLASS_PATTERNS: SHARED_CONFIG.SEMANTIC_CLASS_PATTERNS,
    TEST_ID_ATTRIBUTES: SHARED_CONFIG.TEST_ID_ATTRIBUTES,
    TEXT_CONTENT_TAGS: SHARED_CONFIG.TEXT_CONTENT_TAGS,

    // Confidence scores
    CONFIDENCE: SHARED_CONFIG.CONFIDENCE_SCORES,
    SPECIFICITY: SHARED_CONFIG.SPECIFICITY_SCORES,

    // Event categories
    EVENT_CATEGORIES: SHARED_CONFIG.RECORDING_EVENT_CATEGORIES,
  };

  // ============================================================================
  // SECTION 3: Event Category Helpers
  // ============================================================================

  /**
   * Check if an event category is enabled.
   * @param {string} category - Category name (core, focus, hover, dragDrop, gesture)
   * @returns {boolean}
   */
  function isCategoryEnabled(category) {
    var cat = CONFIG.EVENT_CATEGORIES[category];
    return cat ? cat.enabled : false;
  }

  // ============================================================================
  // SECTION 4: Handler State
  // ============================================================================

  // Input debouncing state
  var inputTarget = null;
  var inputTimeout = null;
  var privateRegion = SHARED_CONFIG.FIELD_POLICY.privateRegion;
  var privateHint = new RegExp(SHARED_CONFIG.FIELD_POLICY.privateHint, 'i');

  // Scroll debouncing state
  var scrollTimeout = null;
  var lastScrollPos = { x: 0, y: 0 };

  // Hover debouncing state
  var hoverTimeout = null;
  var lastHoverTarget = null;

  // Drag/drop state
  var dragState = null;

  // Touch gesture state
  var touchState = null;
  var gestureTarget = null;

  // ============================================================================
  // SECTION 5: Selector Generation
  // ============================================================================

  /**
   * Generate multiple selector candidates for an element.
   * @param {Element} element - The DOM element to generate selectors for
   * @returns {{ primary: string, candidates: Array<{type: string, value: string, confidence: number, specificity: number}> }}
   */
  function generateSelectors(element) {
    var candidates = [];

    // Strategy 1: data-testid
    var testIdSelector = generateTestIdSelector(element);
    if (testIdSelector) candidates.push(testIdSelector);

    // Strategy 2: Unique ID
    var idSelector = generateIdSelector(element);
    if (idSelector) candidates.push(idSelector);

    // Strategy 3: ARIA attributes
    var ariaSelector = generateAriaSelector(element);
    if (ariaSelector) candidates.push(ariaSelector);

    // Strategy 4: Tag + text
    var textSelector = generateTextSelector(element);
    if (textSelector) candidates.push(textSelector);

    // Only designated test IDs are eligible data attributes.
    var cssSelector = generateCssPath(element);
    if (cssSelector) candidates.push(cssSelector);

    var xpathSelector = generateXPathSelector(element);
    if (xpathSelector) candidates.push(xpathSelector);

    // Sort by confidence
    candidates.sort(function (a, b) {
      return b.confidence - a.confidence;
    });

    return {
      primary: candidates[0] ? candidates[0].value : generatePositionalXPath(element),
      candidates: candidates,
    };
  }

  /**
   * Generate a selector using data-testid attribute.
   */
  function generateTestIdSelector(element) {
    for (var i = 0; i < CONFIG.TEST_ID_ATTRIBUTES.length; i++) {
      var attr = CONFIG.TEST_ID_ATTRIBUTES[i];
      var value = element.getAttribute(attr);
      if (value) {
        var selector = '[' + attr + '="' + escapeCssAttr(value) + '"]';
        if (isUniqueSelector(selector)) {
          return {
            type: 'data-testid',
            value: selector,
            confidence: CONFIG.CONFIDENCE.dataTestId,
            specificity: CONFIG.SPECIFICITY.dataTestId,
          };
        }
      }
    }
    return null;
  }

  /**
   * Generate a selector using element ID.
   */
  function generateIdSelector(element) {
    var id = element.id;
    if (!id) return null;

    var isDynamic = isDynamicId(id);
    var selector = '#' + escapeCssSelector(id);

    if (isUniqueSelector(selector)) {
      return {
        type: 'id',
        value: selector,
        confidence: isDynamic ? CONFIG.CONFIDENCE.idDynamic : CONFIG.CONFIDENCE.id,
        specificity: CONFIG.SPECIFICITY.id,
      };
    }
    return null;
  }

  /**
   * Generate a selector using ARIA attributes.
   */
  function generateAriaSelector(element) {
    var ariaLabel = element.getAttribute('aria-label');
    if (ariaLabel) {
      var selector = '[aria-label="' + escapeCssAttr(ariaLabel) + '"]';
      if (isUniqueSelector(selector)) {
        return {
          type: 'aria',
          value: selector,
          confidence: CONFIG.CONFIDENCE.ariaLabel,
          specificity: CONFIG.SPECIFICITY.ariaLabel,
        };
      }
    }
    return null;
  }

  /**
   * Generate a selector using visible text content.
   */
  function generateTextSelector(element) {
    var tag = getTextTag(element);
    if (!tag) return null;

    var text = getVisibleText(element);
    var minLen = SHARED_CONFIG.SELECTOR_DEFAULTS.minTextLength;
    var maxLen = SHARED_CONFIG.SELECTOR_DEFAULTS.maxTextLengthForSelector;
    var truncateLen = SHARED_CONFIG.SELECTOR_DEFAULTS.selectorTextMaxLength;

    if (!text || text.length < minLen || text.length > maxLen) return null;

    // Truncate text for selector stability
    var selectorText = text.length > truncateLen ? text.slice(0, truncateLen) : text;
    var selector = tag + ':has-text("' + selectorText.replace(/"/g, '\\"') + '")';
    return {
      type: 'text',
      value: selector,
      confidence: text.length > 15 ? CONFIG.CONFIDENCE.textLong : CONFIG.CONFIDENCE.textShort,
      specificity: CONFIG.SPECIFICITY.text,
    };
  }

  /**
   * Generate a CSS path selector.
   */
  function generateCssPath(element) {
    var parts = [];
    var current = element;
    var depth = 0;

    while (current && current !== document.body && depth < CONFIG.MAX_SELECTOR_DEPTH) {
      var tag = current.tagName.toLowerCase();
      var stableClasses = getStableClasses(current);

      var part = tag;
      if (stableClasses.length > 0) {
        part = tag + '.' + stableClasses.slice(0, 2).join('.');
      }

      parts.unshift(part);

      var selector = parts.join(' > ');
      if (isUniqueSelector(selector)) {
        return {
          type: 'css',
          value: selector,
          confidence: assessCssStability(selector, stableClasses),
          specificity: CONFIG.SPECIFICITY.cssPath - depth * 5,
        };
      }

      current = current.parentElement;
      depth++;
    }

    // Try with nth-child
    return generateCssPathWithNthChild(element);
  }

  /**
   * Generate a CSS path selector using nth-of-type.
   */
  function generateCssPathWithNthChild(element) {
    var parts = [];
    var current = element;
    var depth = 0;

    while (current && current !== document.body && depth < CONFIG.MAX_SELECTOR_DEPTH) {
      var tag = current.tagName.toLowerCase();
      var parent = current.parentElement;

      var part = tag;
      if (parent) {
        var siblings = Array.from(parent.children).filter(function (s) {
          return s.tagName.toLowerCase() === tag;
        });
        if (siblings.length > 1) {
          var index = siblings.indexOf(current) + 1;
          part = tag + ':nth-of-type(' + index + ')';
        }
      }

      parts.unshift(part);

      var selector = parts.join(' > ');
      if (isUniqueSelector(selector)) {
        return {
          type: 'css',
          value: selector,
          confidence: CONFIG.CONFIDENCE.cssNthChild,
          specificity: CONFIG.SPECIFICITY.cssNthChild - depth * 5,
        };
      }

      current = parent;
      depth++;
    }
    return null;
  }

  /**
   * Generate an XPath selector.
   */
  function generateXPathSelector(element) {
    var tag = element.tagName.toLowerCase();
    var text = getVisibleText(element);
    var maxLen = SHARED_CONFIG.SELECTOR_DEFAULTS.maxTextLengthForSelector;

    if (text && text.length > 0 && text.length <= maxLen) {
      var escapedText = escapeXPathString(text);
      var xpath = '//' + tag + '[contains(text(), ' + escapedText + ')]';
      if (isUniqueXPath(xpath)) {
        return {
          type: 'xpath',
          value: xpath,
          confidence: CONFIG.CONFIDENCE.xpathText,
          specificity: CONFIG.SPECIFICITY.xpathText,
        };
      }
    }

    // Positional fallback
    return {
      type: 'xpath',
      value: generatePositionalXPath(element),
      confidence: CONFIG.CONFIDENCE.xpathPositional,
      specificity: CONFIG.SPECIFICITY.xpathPositional,
    };
  }

  /**
   * Escape string for use in XPath expressions.
   */
  function escapeXPathString(str) {
    var sq = "'";
    var dq = '"';
    if (str.indexOf(sq) !== -1 && str.indexOf(dq) !== -1) {
      var parts = str.split(sq);
      var result = 'concat(';
      for (var i = 0; i < parts.length; i++) {
        if (i > 0) result += ', ' + dq + sq + dq + ', ';
        result += sq + parts[i] + sq;
      }
      result += ')';
      return result;
    }
    if (str.indexOf(sq) !== -1) {
      return dq + str + dq;
    }
    return sq + str + sq;
  }

  /**
   * Generate a positional XPath selector.
   */
  function generatePositionalXPath(element) {
    var parts = [];
    var current = element;

    while (current && current !== document.documentElement) {
      var tag = current.tagName.toLowerCase();
      var parent = current.parentElement;

      if (parent) {
        var siblings = Array.from(parent.children).filter(function (s) {
          return s.tagName.toLowerCase() === tag;
        });
        if (siblings.length > 1) {
          var index = siblings.indexOf(current) + 1;
          parts.unshift(tag + '[' + index + ']');
        } else {
          parts.unshift(tag);
        }
      } else {
        parts.unshift(tag);
      }

      current = parent;
    }

    return '/' + parts.join('/');
  }

  // ============================================================================
  // SECTION 6: Helper Functions
  // ============================================================================

  function isUniqueSelector(selector) {
    try {
      return document.querySelectorAll(selector).length === 1;
    } catch (e) {
      return false;
    }
  }

  function isUniqueXPath(xpath) {
    try {
      var result = document.evaluate(
        xpath,
        document,
        null,
        XPathResult.ORDERED_NODE_SNAPSHOT_TYPE,
        null
      );
      return result.snapshotLength === 1;
    } catch (e) {
      return false;
    }
  }

  function isDynamicId(id) {
    for (var i = 0; i < CONFIG.DYNAMIC_ID_PATTERNS.length; i++) {
      if (CONFIG.DYNAMIC_ID_PATTERNS[i].test(id)) {
        return true;
      }
    }
    return false;
  }

  function getStableClasses(element) {
    return Array.from(element.classList).filter(function (cls) {
      if (!cls.trim()) return false;
      for (var i = 0; i < CONFIG.UNSTABLE_CLASS_PATTERNS.length; i++) {
        if (CONFIG.UNSTABLE_CLASS_PATTERNS[i].test(cls)) {
          return false;
        }
      }
      return true;
    });
  }

  function assessCssStability(selector, stableClasses) {
    var score = CONFIG.CONFIDENCE.cssPath;

    for (var i = 0; i < stableClasses.length; i++) {
      var cls = stableClasses[i];
      for (var j = 0; j < CONFIG.SEMANTIC_CLASS_PATTERNS.length; j++) {
        if (CONFIG.SEMANTIC_CLASS_PATTERNS[j].test(cls)) {
          score += 0.1;
          break;
        }
      }
    }

    if (selector.indexOf('nth-child') !== -1 || selector.indexOf('nth-of-type') !== -1) {
      score -= 0.15;
    }

    var matches = selector.match(/>/g);
    var depth = matches ? matches.length : 0;
    if (depth > 3) score -= 0.05 * (depth - 3);

    return Math.max(0.3, Math.min(0.9, score));
  }

  function getTextTag(element) {
    var tag = element.tagName.toLowerCase();
    return CONFIG.TEXT_CONTENT_TAGS.indexOf(tag) !== -1 ? tag : null;
  }

  function inferRole(element) {
    var tag = element.tagName.toLowerCase();
    var roles = {
      button: 'button',
      a: 'link',
      input:
        element.type === 'checkbox'
          ? 'checkbox'
          : element.type === 'radio'
            ? 'radio'
            : element.type === 'submit'
              ? 'button'
              : 'textbox',
      select: 'combobox',
      textarea: 'textbox',
      img: 'img',
      nav: 'navigation',
      form: 'form',
    };
    return roles[tag] || null;
  }

  function getVisibleText(element) {
    // Never turn a field's current value or text in a private child into
    // a selector, including when a click targets a parent of that child.
    if (element.isContentEditable || element.matches('input,textarea,select') ||
        element.querySelector(privateRegion + ',input,textarea,[contenteditable]')) return '';
    return (element.textContent || '').trim().slice(0, CONFIG.MAX_TEXT_LENGTH);
  }

  function isSensitiveInput(element) {
    if (!element || !element.closest) return true;
    if (element.closest(privateRegion) || element.isContentEditable) return true;
    if (!element.matches('input,textarea,select')) return false;
    if (element.type === 'password' || element.type === 'hidden' || element.type === 'file') return true;
    var hints = SHARED_CONFIG.FIELD_POLICY.hints.map(function(key) {
      return element.getAttribute(key);
    }).join(' ');
    return privateHint.test(hints);
  }

  function escapeCssSelector(str) {
    return str.replace(/([!"#$%&'()*+,./:;<=>?@[\\\]^`{|}~])/g, '\\$1');
  }

  function escapeCssAttr(str) {
    return str.replace(/"/g, '\\"').replace(/\n/g, '\\n');
  }

  // ============================================================================
  // SECTION 7: Element Metadata Extraction
  // ============================================================================

  function extractElementMeta(element) {
    var style = window.getComputedStyle(element);
    var tag = element.tagName.toLowerCase();

    return {
      tagName: tag,
      id: element.id || undefined,
      className: element.className || undefined,
      innerText: getVisibleText(element) || undefined,
      attributes: getRelevantAttributes(element),
      isVisible:
        style.display !== 'none' &&
        style.visibility !== 'hidden' &&
        parseFloat(style.opacity) > 0,
      isEnabled: !element.disabled,
      role: element.getAttribute('role') || inferRole(element) || undefined,
      ariaLabel: element.getAttribute('aria-label') || undefined,
    };
  }

  function getRelevantAttributes(element) {
    var attrs = {};
    // Free-form data attributes and link targets can contain credentials.
    var fields = ['type', 'name', 'autocomplete', 'role'];
    for (var i = 0; i < fields.length; i++) {
      var val = element.getAttribute(fields[i]);
      if (val) attrs[fields[i]] = val.slice(0, 100);
    }
    return attrs;
  }

  function getBoundingBox(element) {
    var rect = element.getBoundingClientRect();
    return {
      x: rect.x,
      y: rect.y,
      width: rect.width,
      height: rect.height,
    };
  }

  function getModifiers(event) {
    var mods = [];
    if (event.ctrlKey) mods.push('ctrl');
    if (event.shiftKey) mods.push('shift');
    if (event.altKey) mods.push('alt');
    if (event.metaKey) mods.push('meta');
    return mods;
  }

  // ============================================================================
  // SECTION 8: Core Capture Function
  // ============================================================================

  /**
   * Capture an action and send it to Playwright.
   * @param {string} type - Action type
   * @param {Element} target - Target element
   * @param {Event} event - Original event
   * @param {object} payload - Additional payload data
   */
  function captureAction(type, target, event, payload) {
    // Early exit if not active
    if (!isActive) return;

    payload = payload || {};
    if (type !== 'input' && inputTarget) flushInput();
    if (isSensitiveInput(target)) return;

    // Track that we captured an event (passed isActive check)
    window.__vrooli_recording_telemetry.eventsCaptured++;
    window.__vrooli_recording_telemetry.lastEventAt = Date.now();
    window.__vrooli_recording_telemetry.lastEventType = type;

    var action = {
      actionType: type,
      timestamp: Date.now(),
      selector: generateSelectors(target),
      elementMeta: extractElementMeta(target),
      boundingBox: getBoundingBox(target),
      cursorPos: event && Number.isFinite(event.clientX) && Number.isFinite(event.clientY)
        ? { x: event.clientX, y: event.clientY } : null,
      url: window.location.origin + window.location.pathname,
      frameId: window.frameElement ? window.frameElement.id || 'frame' : null,
      payload: payload,
    };


    // The owner acknowledges the observation after it accepts delivery.
    sendEvent(action);
  }

  // ============================================================================
  // SECTION 9: Handler Functions - Core (Always Enabled)
  // ============================================================================

  function isTouchClick(e) {
    return e.pointerType === 'touch' || !!(e.sourceCapabilities && e.sourceCapabilities.firesTouchEvents);
  }

  var forwardedControl = null;
  function handleClick(e) {
    // A label also activates its control in this event turn. Chromium
    // repeats the pointer coordinates. Replaying both would undo a toggle.
    if (forwardedControl && forwardedControl.target === e.target &&
        (e.detail === 0 || (forwardedControl.x === e.clientX && forwardedControl.y === e.clientY))) {
      forwardedControl = null;
      return;
    }
    var label = e.target.closest && e.target.closest('label');
    if (label && label.control && label.control !== e.target && !e.target.closest('a,button')) {
      if (isSensitiveInput(label.control)) return;
      forwardedControl = { target: label.control, x: e.clientX, y: e.clientY };
      setTimeout(function () { forwardedControl = null; }, 0);
    }
    // A long press can produce a trusted click on release. The replayed touch
    // produces that same click. Never discard a real mouse or keyboard click.
    if (gestureTarget && isTouchClick(e) && e.target === gestureTarget) {
      gestureTarget = null;
      return;
    }
    window.__vrooli_recording_telemetry.eventsDetected++;
    captureAction('click', e.target, e, {
      button: e.button === 0 ? 'left' : e.button === 2 ? 'right' : 'middle',
      modifiers: getModifiers(e),
      // Native click detail already includes the series ordinal. A separate
      // dblclick listener would add a third observation after the second click.
      clickCount: e.detail >= 1 && e.detail <= 3 ? e.detail : 1,
    });
  }

  /**
   * Handle context menu (right-click) events.
   */
  function handleContextMenu(e) {
    if (isTouchClick(e) && (touchState || gestureTarget === e.target)) return;
    window.__vrooli_recording_telemetry.eventsDetected++;
    captureAction('click', e.target, e, {
      button: 'right',
      modifiers: getModifiers(e),
      clickCount: 1,
    });
  }

  /**
   * Handle input events (debounced).
   */
  function handleInput(e) {
    var target = e.target;

    // The corresponding native click already records checkbox and radio changes.
    if (target.tagName !== 'INPUT' && target.tagName !== 'TEXTAREA') return;
    if (target.type === 'checkbox' || target.type === 'radio') return;

    // Track the edit, never its contents. A reviewed parameter supplies the
    // value when the resulting program runs, including after paste or IME.
    if (target !== inputTarget) flushInput();
    if (isSensitiveInput(target)) return;
    window.__vrooli_recording_telemetry.eventsDetected++;
    inputTarget = target;
    clearTimeout(inputTimeout);
    inputTimeout = setTimeout(flushInput, CONFIG.INPUT_DEBOUNCE_MS);
  }

  function flushInput() {
    clearTimeout(inputTimeout);
    var target = inputTarget;
    inputTarget = null;
    if (target) captureAction('input', target, null, {});
  }

  /**
   * Handle change events (for select elements).
   */
  function handleChange(e) {
    window.__vrooli_recording_telemetry.eventsDetected++;
    var target = e.target;

    if (target.tagName === 'SELECT') {
      var option = target.options[target.selectedIndex];
      captureAction('select', target, e, {
        value: target.value,
        selectedText: option ? option.text : '',
        selectedIndex: target.selectedIndex,
      });
    }
  }

  /**
   * Handle scroll events (debounced).
   */
  function handleScroll(e) {
    window.__vrooli_recording_telemetry.eventsDetected++;
    clearTimeout(scrollTimeout);
    scrollTimeout = setTimeout(function () {
      var target = e.target === document ? document.documentElement : e.target;
      var scrollX = window.scrollX;
      var scrollY = window.scrollY;

      // Only capture if scroll position changed significantly
      var deltaX = Math.abs(scrollX - lastScrollPos.x);
      var deltaY = Math.abs(scrollY - lastScrollPos.y);

      if (deltaX > 50 || deltaY > 50) {
        captureAction('scroll', target, e, {
          scrollX: scrollX,
          scrollY: scrollY,
          deltaX: scrollX - lastScrollPos.x,
          deltaY: scrollY - lastScrollPos.y,
        });
        lastScrollPos = { x: scrollX, y: scrollY };
      }
    }, CONFIG.SCROLL_DEBOUNCE_MS);
  }

  /**
   * Handle keydown events (for special keys).
   */
  function handleKeydown(e) {
    window.__vrooli_recording_telemetry.eventsDetected++;
    // Replaying a clipboard shortcut would read a different operator's data.
    // The resulting input event already represents the edit, including a clear.
    if (e.isComposing || ['Shift', 'Control', 'Meta', 'Alt', 'AltGraph'].includes(e.key)) return;
    if ((e.ctrlKey || e.metaKey) && ['x', 'v', 'c'].includes(e.key.toLowerCase())) return;
    if (e.target.matches && e.target.matches('input,textarea') &&
        (e.key === 'Backspace' || e.key === 'Delete' || (e.shiftKey && e.key === 'Insert'))) return;
    // Capture special key combinations
    var specialKeys = [
      'Enter',
      'Escape',
      'Tab',
      'Backspace',
      'Delete',
      'ArrowUp',
      'ArrowDown',
      'ArrowLeft',
      'ArrowRight',
    ];

    if (specialKeys.indexOf(e.key) !== -1 || e.ctrlKey || e.metaKey) {
      captureAction('keyboard', e.target, e, {
        key: e.key,
        code: e.code,
        modifiers: getModifiers(e),
      });
    }
  }

  // ============================================================================
  // SECTION 10: Handler Functions - Focus Category
  // ============================================================================

  /**
   * Handle focus events.
   */
  function handleFocus(e) {
    window.__vrooli_recording_telemetry.eventsDetected++;
    var target = e.target;

    // Only capture focus on form elements
    if (
      target.tagName === 'INPUT' ||
      target.tagName === 'TEXTAREA' ||
      target.tagName === 'SELECT'
    ) {
      captureAction('focus', target, e, {});
    }
  }

  /**
   * Handle blur events.
   */
  function handleBlur(e) {
    window.__vrooli_recording_telemetry.eventsDetected++;
    var target = e.target;

    // Only capture blur on form elements
    if (
      target.tagName === 'INPUT' ||
      target.tagName === 'TEXTAREA' ||
      target.tagName === 'SELECT'
    ) {
      captureAction('blur', target, e, {});
    }
  }

  // ============================================================================
  // SECTION 11: Handler Functions - Hover Category
  // ============================================================================

  /**
   * Handle mouseenter events (debounced).
   */
  function handleMouseenter(e) {
    window.__vrooli_recording_telemetry.eventsDetected++;
    var target = e.target;

    // Skip if same target (prevent spam)
    if (target === lastHoverTarget) return;

    // Debounce hover events
    clearTimeout(hoverTimeout);
    hoverTimeout = setTimeout(function () {
      lastHoverTarget = target;
      captureAction('hover', target, e, {});
    }, CONFIG.HOVER_DEBOUNCE_MS);
  }

  // ============================================================================
  // SECTION 12: Handler Functions - Drag/Drop Category
  // ============================================================================

  // Only a completed drop is replayable. The source may move or vanish
  // while the pointer is held. Capture its locator at drag start.
  function handleDragstart(e) {
    if (!isActive) return;
    window.__vrooli_recording_telemetry.eventsDetected++;
    dragState = isSensitiveInput(e.target) ? null : generateSelectors(e.target).primary;
  }

  function handleDrop(e) {
    var source = dragState;
    dragState = null;
    if (!source || !isActive) return;
    window.__vrooli_recording_telemetry.eventsDetected++;
    var box = e.target.getBoundingClientRect();
    captureAction('drag-drop', e.target, e, {
      sourceSelector: source,
      targetOffsetX: Math.round(e.clientX - box.left - box.width / 2),
      targetOffsetY: Math.round(e.clientY - box.top - box.height / 2),
    });
  }

  function handleDragend() {
    dragState = null;
  }

  // A normal tap already produces a click. Track a continuous single
  // contact only, discard multi-touch and cancelled gestures.
  function handleTouch(e) {
    if (!isActive) return;
    window.__vrooli_recording_telemetry.eventsDetected++;
    var start = touchState;
    touchState = null;
    gestureTarget = null;
    if (e.type === 'touchstart' && e.touches.length === 1) {
      touchState = { point: e.touches[0], at: e.timeStamp, target: e.target };
      return;
    }
    if (e.type !== 'touchend' || !start || e.changedTouches.length !== 1) return;
    var end = e.changedTouches[0];
    if (end.identifier !== start.point.identifier) return;
    var dx = end.clientX - start.point.clientX;
    var dy = end.clientY - start.point.clientY;
    var distance = Math.max(Math.abs(dx), Math.abs(dy));
    var durationMs = Math.round(e.timeStamp - start.at);
    if (distance > 50 || durationMs >= 500) gestureTarget = start.target;
    if (distance > 50) {
      captureAction('gesture', start.target, end, {
        gestureType: 'swipe',
        direction: Math.abs(dx) > Math.abs(dy) ? (dx > 0 ? 'right' : 'left') : (dy > 0 ? 'down' : 'up'),
        distance: Math.round(distance),
        durationMs: durationMs,
      });
    } else if (durationMs >= 500) {
      captureAction('gesture', start.target, end, {
        gestureType: 'long-press',
        durationMs: durationMs,
      });
    }
  }

  // ============================================================================
  // SECTION 14: Handler Registration
  // ============================================================================

  /**
   * Register core handlers (always enabled).
   * Uses addTrackedListener for cleanup support.
   */
  function registerCoreHandlers() {
    addTrackedListener(document, 'click', handleClick, true);
    addTrackedListener(document, 'contextmenu', handleContextMenu, true);
    addTrackedListener(document, 'input', handleInput, true);
    addTrackedListener(document, 'change', handleChange, true);
    addTrackedListener(document, 'scroll', handleScroll, true);
    addTrackedListener(document, 'keydown', handleKeydown, true);

    // Flush input on unload
    addTrackedListener(window, 'beforeunload', function () {
      flushInput();
    });
  }

  /**
   * Register focus handlers (if enabled).
   * Uses addTrackedListener for cleanup support.
   */
  function registerFocusHandlers() {
    addTrackedListener(document, 'focus', handleFocus, true);
    addTrackedListener(document, 'blur', handleBlur, true);
  }

  /**
   * Register hover handlers (if enabled).
   * Uses addTrackedListener for cleanup support.
   */
  function registerHoverHandlers() {
    addTrackedListener(document, 'mouseenter', handleMouseenter, true);
  }

  /**
   * Register drag/drop handlers (if enabled).
   * Uses addTrackedListener for cleanup support.
   */
  function registerDragDropHandlers() {
    addTrackedListener(document, 'dragstart', handleDragstart, true);
    addTrackedListener(document, 'drop', handleDrop, true);
    addTrackedListener(document, 'dragend', handleDragend, true);
  }

  /**
   * Register gesture handlers (if enabled).
   * Uses addTrackedListener for cleanup support.
   */
  function registerGestureHandlers() {
    addTrackedListener(document, 'touchstart', handleTouch, true);
    addTrackedListener(document, 'touchend', handleTouch, true);
    addTrackedListener(document, 'touchcancel', handleTouch, true);
  }

  /**
   * Register all handlers based on category configuration.
   */
  function registerAllHandlers() {
    // Core handlers - always registered
    registerCoreHandlers();

    // Focus handlers - register if enabled
    if (isCategoryEnabled('focus')) {
      registerFocusHandlers();
    }

    // Hover handlers - register if enabled
    if (isCategoryEnabled('hover')) {
      registerHoverHandlers();
    }

    // Drag/drop handlers - register if enabled
    if (isCategoryEnabled('dragDrop')) {
      registerDragDropHandlers();
    }

    // Gesture handlers - register if enabled
    if (isCategoryEnabled('gesture')) {
      registerGestureHandlers();
    }
  }

  // ============================================================================
  // Navigation is observed by the driver after commit. Leave History and
  // default link handling entirely with the application.
  window.__vrooli_recording_control = async function (action, id) {
    if (action === 'start' && id) {
      if (captureFailure || (sessionId && sessionId !== id)) {
        throw new Error('Previous recording delivery is still pending');
      }
      sessionId = id;
      isActive = true;
    } else if (action === 'stop') {
      dragState = null;
      touchState = null;
      gestureTarget = null;
      flushInput();
      isActive = false;
      await processEventQueue();
      if (captureFailure) throw new Error(captureFailure);
      sessionId = null;
    }
  };

  registerAllHandlers();
  window.__generateSelectors = generateSelectors;
  window.__isRecordingActive = function () {
    return isActive;
  };

  // ============================================================================
  // SECTION 18: Cleanup Function (for idempotent re-injection)
  // ============================================================================

  /**
   * Cleanup function - called before re-initialization.
   * Removes all event listeners and resets state.
   * This enables safe re-injection without listener accumulation.
   */
  window.__vrooli_recording_cleanup = function() {
    if (eventQueue.length) throw new Error('Recording delivery is still pending');
    // Remove all tracked event listeners
    for (var i = 0; i < registeredListeners.length; i++) {
      var l = registeredListeners[i];
      try {
        l.target.removeEventListener(l.event, l.handler, l.options);
      } catch (e) {
        // Target may have been removed from DOM, ignore
      }
    }
    registeredListeners = [];

    // Clear pending debounce timeouts
    if (typeof inputTimeout !== 'undefined' && inputTimeout) {
      clearTimeout(inputTimeout);
    }
    if (typeof scrollTimeout !== 'undefined' && scrollTimeout) {
      clearTimeout(scrollTimeout);
    }
    if (typeof hoverTimeout !== 'undefined' && hoverTimeout) {
      clearTimeout(hoverTimeout);
    }

    // Clear event queue retry timer
    if (queueRetryTimer) {
      clearTimeout(queueRetryTimer);
      queueRetryTimer = null;
    }
    // Applications may have installed their own wrapper while recording.
    isActive = false;
    [
      '__vrooli_recording_script_loaded', '__vrooli_recording_script_load_time',
      '__vrooli_recording_script_version', '__vrooli_recording_script_context',
      '__vrooli_recording_ready', '__vrooli_recording_handlers_count',
      '__vrooli_recording_telemetry', '__vrooli_recording_getQueueStatus',
      '__vrooli_recording_control', '__vrooli_recording_cleanup',
      '__generateSelectors', '__isRecordingActive',
    ].forEach(function (key) { delete window[key]; });
  };

  // SECTION 19: Verification Markers (set at end of initialization)
  // ============================================================================

  // VERIFICATION: Mark script as fully initialized and ready
  window.__vrooli_recording_ready = true;
  window.__vrooli_recording_handlers_count = registeredListeners.length;


  } catch (e) {
    // Surface setup failures through the driver without modifying page console evidence.
    // Mark as not ready on error
    window.__vrooli_recording_ready = false;
    window.__vrooli_recording_init_error = 'Recorder setup failed';
  }
})();
