function documentGeometry(doc) {
  var root = doc.documentElement;
  var body = doc.body || root;
  return {
    scrollWidth: Math.max(root.scrollWidth || 0, body.scrollWidth || 0),
    scrollHeight: Math.max(root.scrollHeight || 0, body.scrollHeight || 0),
    clientWidth: root.clientWidth || 0,
    clientHeight: root.clientHeight || 0
  };
}
