package script

import (
	"strings"
	"testing"
)

// The checks below follow those of Acid3 for traversal and ranges; a tree
// below an element that is not in the document stands for a document.
const checks = `
function fail(message) { throw { message: message }; }
function assert(c, message) { if (!c) fail(message); }
function assertEquals(a, b, message) {
  if (a != b) fail("expected '" + b + "' but got '" + a + "' - " + message);
}
function testDoc() {
  var root = document.createElement('x-html');
  var head = root.appendChild(document.createElement('x-head'));
  head.appendChild(document.createElement('title'));
  var body = root.appendChild(document.createElement('x-body'));
  return {
    documentElement: root, body: body,
    createElement: function (n) { return document.createElement(n); },
    createTextNode: function (s) { return document.createTextNode(s); },
    createComment: function (s) { return document.createComment(s); },
    createRange: function () { return document.createRange(); },
    createNodeIterator: function (a, b, c) { return document.createNodeIterator(a, b, c); },
    getElementsByTagName: function (t) { return root.getElementsByTagName(t); },
  };
}
function run(f) {
  try { f(); return 'ok'; } catch (e) { return e.message || String(e); }
}
`

func runChecks(t *testing.T, tests map[string]string) {
	t.Helper()
	p, _ := page(t, `<!DOCTYPE html><html><head></head><body><p id=p>Hello</p></body></html>`, "http://x/")
	eval(t, p, checks)
	for name, code := range tests {
		if got := eval(t, p, "run(function () {"+code+"})"); got != "ok" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestTraversal(t *testing.T) {
	runChecks(t, map[string]string{
		"filters and exceptions": `
      var doc = testDoc();
      var iteration = 0;
      var exception = "Roses";
      var test = function(node) {
        iteration += 1;
        switch (iteration) {
          case 1: case 3: case 4: case 6: case 7: case 8: case 9: case 14: case 15: throw exception;
          case 2: case 5: case 10: case 11: case 12: case 13: return true;
          default: throw 0;
        };
      };
      var check = function(o, method) {
        var ok = false;
        try { o[method](); } catch (e) { if (e === exception) ok = true; }
        assert(ok, "method " + o + "." + method + "() didn't forward exception");
      };
      var i = doc.createNodeIterator(doc.documentElement, 0xFFFFFFFF, test, true);
      check(i, "nextNode");
      assertEquals(i.nextNode(), doc.documentElement, "i.nextNode() didn't return the right node");
      check(i, "previousNode");
      var w = document.createTreeWalker(doc.documentElement, 0xFFFFFFFF, test, true);
      check(w, "nextNode");
      assertEquals(w.nextNode(), doc.documentElement.firstChild, "w.nextNode() didn't return the right node");
      check(w, "previousNode");
      check(w, "firstChild");
      check(w, "lastChild");
      check(w, "nextSibling");
      assertEquals(iteration, 9, "iterations went wrong");
      assertEquals(w.previousSibling(), null, "w.previousSibling() didn't return the right node");
      assertEquals(iteration, 9, "filter called incorrectly for previousSibling()");
      assertEquals(w.lastChild(), doc.getElementsByTagName('title')[0], "w.lastChild() didn't return the right node");
      assertEquals(w.nextSibling(), null, "w.nextSibling() didn't return the right node");
      assertEquals(iteration, 11, "filter called incorrectly for nextSibling()");
      assertEquals(w.parentNode(), doc.documentElement.firstChild, "w.parentNode() didn't return the right node");
      assertEquals(w.nextSibling(), doc.documentElement.lastChild, "w.nextSibling() didn't return the right node");
      check(w, "previousSibling");
      check(w, "parentNode");`,
		"removing nodes while iterating": `
      var count = 0;
      var expect = function(n, node1, node2) {
        count += 1;
        assert(n == count, "reached expectation " + n + " when expecting expectation " + count);
        assertEquals(node1, node2, "expectation " + count + " failed");
      };
      var doc = testDoc();
      var t1 = doc.body.appendChild(doc.createElement('t1'));
      var t2 = doc.body.appendChild(doc.createElement('t2'));
      var t3 = doc.body.appendChild(doc.createElement('t3'));
      var t4 = doc.body.appendChild(doc.createElement('t4'));
      var callCount = 0;
      var filterFunctions = [
        function (node) { expect(1, node, doc.body); return true; },
        function (node) { expect(3, node, t1); return true; },
        function (node) { expect(5, node, t2); return true; },
        function (node) { expect(7, node, t3); doc.body.removeChild(t4); return true; },
        function (node) { expect(9, node, t4); return true; },
        function (node) { expect(11, node, t4); doc.body.removeChild(t4); return 2; },
        function (node) { expect(12, node, t3); return true; },
        function (node) { expect(14, node, t2); doc.body.removeChild(t2); return true; },
        function (node) { expect(16, node, t1); return true; },
      ];
      var i = doc.createNodeIterator(doc.documentElement.lastChild, 0xFFFFFFFF, function (node) { return filterFunctions[callCount++](node); }, true);
      expect(2, i.nextNode(), doc.body);
      expect(4, i.nextNode(), t1);
      expect(6, i.nextNode(), t2);
      expect(8, i.nextNode(), t3);
      doc.body.appendChild(t4);
      expect(10, i.nextNode(), t4);
      expect(13, i.previousNode(), t3);
      expect(15, i.previousNode(), t2);
      expect(17, i.previousNode(), t1);`,
		"the infinite iterator": `
      var doc = testDoc();
      for (var i = 0; i < 5; i += 1) {
        doc.body.appendChild(doc.createElement('section'));
        doc.body.lastChild.title = i;
      }
      var count = 0;
      var test = function() {
        if (count > 3 && count < 12)
          doc.body.appendChild(doc.body.firstChild);
        count += 1;
        return (count % 2 == 0) ? 1 : 2;
      };
      var i = doc.createNodeIterator(doc.body, 0xFFFFFFFF, test, true);
      assertEquals(i.nextNode().title, "0", "failure 1");
      assertEquals(i.nextNode().title, "2", "failure 2");
      assertEquals(i.nextNode().title, "4", "failure 3");
      assertEquals(i.nextNode().title, "1", "failure 4");
      assertEquals(i.nextNode().title, "3", "failure 5");
      assertEquals(i.nextNode().title, "0", "failure 6");
      assertEquals(i.nextNode().title, "2", "failure 7");
      assertEquals(i.nextNode(), null, "failure 8");`,
		"walking outside a tree": `
      var doc = testDoc();
      var p = doc.createElement('p');
      doc.body.appendChild(p);
      var b = doc.body;
      var w = document.createTreeWalker(b, 0xFFFFFFFF, null, true);
      assertEquals(w.currentNode, b, "basic use of TreeWalker failed: currentNode");
      assertEquals(w.lastChild(), p, "basic use of TreeWalker failed: lastChild()");
      assertEquals(w.previousNode(), b, "basic use of TreeWalker failed: previousNode()");
      doc.documentElement.removeChild(b);
      assertEquals(w.lastChild(), p, "TreeWalker failed after removing the current node from the tree");
      assertEquals(w.nextNode(), null, "failed to walk into the end of a subtree");
      doc.documentElement.appendChild(p);
      assertEquals(w.previousNode(), doc.getElementsByTagName('title')[0], "failed to handle regrafting correctly");
      p.appendChild(b);
      assertEquals(w.nextNode(), p, "couldn't retrace steps");
      assertEquals(w.nextNode(), b, "couldn't step back into root");
      assertEquals(w.previousNode(), null, "root didn't retake its rootish position");`,
		"iterator state": `
      var i = document.createNodeIterator(document.body, NodeFilter.SHOW_TEXT);
      assertEquals(i.root, document.body, "root");
      assertEquals(i.whatToShow, 4, "whatToShow");
      assertEquals(i.filter, null, "filter");
      assertEquals(i.referenceNode, document.body, "referenceNode");
      assertEquals(i.pointerBeforeReferenceNode, true, "pointerBeforeReferenceNode");
      var t = i.nextNode();
      assertEquals(t.data, "Hello", "text");
      assertEquals(i.pointerBeforeReferenceNode, false, "after nextNode");
      assertEquals(i.nextNode(), null, "end");
      var w = document.createTreeWalker(document.body, NodeFilter.SHOW_ELEMENT, { acceptNode: function (n) { return n.id == 'p' ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP; } });
      assertEquals(w.nextNode().id, "p", "object filter");
      var inner = null;
      var w2 = document.createTreeWalker(document.body, 1, function (n) { try { w2.nextNode(); } catch (e) { inner = e; } return 1; });
      w2.nextNode();
      assertEquals(inner && inner.code, 11, "a filter that walks again");`,
	})
}

func TestRange(t *testing.T) {
	runChecks(t, map[string]string{
		"moving boundary points": `
      var root = document.createElement("root");
      var doc = document.createElement("doc");
      doc.appendChild(root);
      var e1 = root.appendChild(document.createElement("e"));
      var e2 = root.appendChild(document.createElement("e"));
      var e3 = root.appendChild(document.createElement("e"));
      var r = document.createRange();
      r.setStart(e2, 0);
      r.setEnd(e3, 0);
      assert(!r.collapsed, "non-empty range claims to be collapsed");
      r.setEnd(e1, 0);
      assert(r.collapsed, "setEnd() didn't collapse the range");
      assertEquals(r.startContainer, e1, "startContainer is wrong after setEnd()");
      r.setStartBefore(e3);
      assert(r.collapsed, "setStartBefore() didn't collapse the range");
      assertEquals(r.startContainer, root, "startContainer is wrong after setStartBefore()");
      assertEquals(r.startOffset, 2, "startOffset is wrong after setStartBefore()");
      assertEquals(r.endOffset, 2, "endOffset is wrong after setStartBefore()");
      r.setEndAfter(root);
      assert(!r.collapsed, "setEndAfter() didn't uncollapse the range");
      assertEquals(r.endContainer, doc, "endContainer is wrong after setEndAfter()");
      assertEquals(r.endOffset, 1, "endOffset is wrong after setEndAfter()");
      r.setStartAfter(e2);
      assertEquals(r.startOffset, 2, "startOffset is wrong after setStartAfter()");
      var msg = '';
      try {
        r.setEndBefore(doc);
        msg = "no exception thrown for setEndBefore() the root";
      } catch (e) {
        if (e.code != e.INVALID_NODE_TYPE_ERR) msg = 'wrong exception raised from setEndBefore()';
      }
      assert(msg == "", msg);
      r.collapse(false);
      assert(r.collapsed, "collapse() collapsed the range");
      assertEquals(r.startContainer, doc, "startContainer is wrong after collapse()");
      assertEquals(r.startOffset, 1, "startOffset is wrong after collapse()");
      r.selectNodeContents(root);
      assertEquals(r.startOffset, 0, "startOffset is wrong after selectNodeContents()");
      assertEquals(r.endOffset, 3, "endOffset is wrong after selectNodeContents()");
      r.selectNode(e2);
      assertEquals(r.startContainer, root, "startContainer is wrong after selectNode()");
      assertEquals(r.startOffset, 1, "startOffset is wrong after selectNode()");
      assertEquals(r.endOffset, 2, "endOffset is wrong after selectNode()");`,
		"extractContents": `
      var doc = testDoc();
      var h1 = doc.createElement('h1');
      var t1 = doc.createTextNode('Hello ');
      h1.appendChild(t1);
      var em = doc.createElement('em');
      var t2 = doc.createTextNode('Wonderful');
      em.appendChild(t2);
      h1.appendChild(em);
      var t3 = doc.createTextNode(' Kitty');
      h1.appendChild(t3);
      doc.body.appendChild(h1);
      var p = doc.createElement('p');
      var t4 = doc.createTextNode('How are you?');
      p.appendChild(t4);
      doc.body.appendChild(p);
      var r = doc.createRange();
      r.selectNodeContents(doc.documentElement);
      assertEquals(r.toString(), "Hello Wonderful KittyHow are you?", "toString() on range selecting Document gave wrong output");
      r.setStart(t2, 6);
      r.setEnd(p, 0);
      assertEquals(r.toString(), "ful Kitty", "toString() on range crossing text nodes gave wrong output");
      var c = r.cloneContents();
      assertEquals(c.childNodes[0].textContent, "ful Kitty", "cloneContents");
      assertEquals(t2.data, "Wonderful", "cloneContents changed the text");
      var f = r.extractContents();
      assertEquals(f.nodeType, 11, "failure 1");
      assert(f.childNodes.length == 2, "expected two children in the result, got " + f.childNodes.length);
      assertEquals(f.childNodes[0].tagName, "H1", "failure 3");
      assert(f.childNodes[0] != h1, "failure 4");
      assertEquals(f.childNodes[0].childNodes.length, 2, "failure 5");
      assertEquals(f.childNodes[0].childNodes[0].tagName, "EM", "failure 6");
      assert(f.childNodes[0].childNodes[0] != em, "failure 7");
      assertEquals(f.childNodes[0].childNodes[0].childNodes.length, 1, "failure 8");
      assertEquals(f.childNodes[0].childNodes[0].childNodes[0].data, "ful", "failure 9");
      assert(f.childNodes[0].childNodes[0].childNodes[0] != t2, "failure 10");
      assertEquals(f.childNodes[0].childNodes[1], t3, "failure 11");
      assertEquals(f.childNodes[1].tagName, "P", "failure 13");
      assertEquals(f.childNodes[1].childNodes.length, 0, "failure 14");
      assert(f.childNodes[1] != p, "failure 15");
      assertEquals(t2.data, "Wonder", "the text left");
      assert(r.collapsed && r.startContainer == doc.body && r.startOffset == 1, "where the range went");`,
		"comments": `
      var c1 = document.createComment("11111");
      document.appendChild(c1);
      var r = document.createRange();
      r.selectNode(c1);
      var msg = 'wrong exception raised';
      try {
        r.surroundContents(document.createElement('a'));
        msg = 'no exception raised';
      } catch (e) {
        if (e.code == 3) msg = '';
      }
      if (c1.parentNode == document) document.removeChild(c1);
      assert(msg == '', "when inserting <a> into Document with another child: " + msg);
      var doc = testDoc();
      var c2 = doc.createComment("22222");
      doc.body.appendChild(c2);
      var c3 = doc.createComment("33333");
      doc.body.appendChild(c3);
      r = doc.createRange();
      r.setStart(c2, 2);
      r.setEnd(c3, 3);
      msg = 'no exception raised';
      try {
        r.surroundContents(doc.createElement('a'));
      } catch (e) {
        if (e.code == 11) msg = '';
      }
      assert(msg == '', "when trying to surround two halves of comment: " + msg);
      assertEquals(r.toString(), "", "comments returned text");`,
		"insertion into text": `
      var doc = testDoc();
      var p = doc.createElement('p');
      var t1 = doc.createTextNode('12345');
      p.appendChild(t1);
      var t2 = doc.createTextNode('ABCDE');
      p.appendChild(t2);
      doc.body.appendChild(p);
      var r = doc.createRange();
      r.setStart(p.firstChild, 2);
      r.setEnd(p.firstChild, 3);
      assertEquals(r.commonAncestorContainer, p.firstChild, "commonAncestorContainer is wrong at start");
      assertEquals(r.toString(), "3", "range in text node stringification failed");
      r.insertNode(p.lastChild);
      assertEquals(p.childNodes.length, 3, "insertion of node made wrong number of child nodes");
      assertEquals(p.childNodes[0], t1, "unexpected first text node");
      assertEquals(p.childNodes[0].data, "12", "unexpected first text node contents");
      assertEquals(p.childNodes[1], t2, "unexpected second text node");
      assertEquals(p.childNodes[2].data, "345", "unexpected third text node contents");
      assert(!r.collapsed, "collapsed is wrong after insertion");
      assert(r.toString().match(/^ABCDE/), "range didn't start with the expected text; range stringified to '" + r.toString() + "'");`,
		"deletion": `
      var doc = testDoc();
      var p = doc.createElement('p');
      p.appendChild(doc.createTextNode("12345"));
      doc.body.appendChild(p);
      var r = doc.createRange();
      r.setStart(doc.body, 0);
      r.setEnd(doc.body, 1);
      r.setStart(p.firstChild, 2);
      assert(!r.collapsed, "collapsed is wrong at start");
      assertEquals(r.commonAncestorContainer, doc.body, "commonAncestorContainer is wrong at start");
      doc.body.removeChild(p);
      assert(r.collapsed, "collapsed is wrong after deletion");
      assertEquals(r.startContainer, doc.body, "startContainer is wrong after deletion");
      assertEquals(r.startOffset, 0, "startOffset is wrong after deletion");
      assertEquals(r.endOffset, 0, "endOffset is wrong after deletion");`,
		"text changes": `
      var p = document.createElement('p');
      var t = p.appendChild(document.createTextNode('abcdef'));
      var r = document.createRange();
      r.setStart(t, 2);
      r.setEnd(t, 5);
      t.insertData(0, 'xx');
      assertEquals(r.startOffset + ',' + r.endOffset, '4,7', "insertData");
      t.deleteData(3, 2);
      assertEquals(r.startOffset + ',' + r.endOffset, '3,5', "deleteData");
      assertEquals(r.toString(), 'de', "text after the changes");
      var u = t.splitText(4);
      assertEquals(r.endContainer, u, "splitText moves the end");
      assertEquals(r.endOffset, 1, "splitText end offset");
      p.normalize();
      assertEquals(p.childNodes.length, 1, "normalize");
      assertEquals(r.endContainer, t, "normalize moves the end back");
      assertEquals(r.toString(), 'de', "text after normalize");
      r.deleteContents();
      assertEquals(t.data, 'xxaf', "deleteContents");
      assertEquals(r.compareBoundaryPoints(Range.START_TO_END, r.cloneRange()), 0, "compareBoundaryPoints");
      assertEquals(r.comparePoint(t, 0), -1, "comparePoint");
      assert(r.isPointInRange(t, 3), "isPointInRange");
      assert(r.intersectsNode(t), "intersectsNode");
      try { t.substringData(9, 1); fail("no exception for substringData"); } catch (e) { assertEquals(e.code, 1, "substringData"); }`,
	})
}

func TestNamesAndExceptions(t *testing.T) {
	p, _ := page(t, `<!DOCTYPE html><html><body></body></html>`, "http://x/")
	for code, want := range map[string]string{
		`var e = document.createElementNS('http://ns.example.com/', 'prefix:localname');
		 [e.tagName, e.nodeName, e.prefix, e.localName, e.namespaceURI].join()`: "prefix:localname,prefix:localname,prefix,localname,http://ns.example.com/",
		`var e = document.createElementNS(null, 'x'); [e.namespaceURI, e.prefix, e.localName].join()`: ",,x",
		`document.createElementNS('http://www.w3.org/1999/xhtml', 'p').tagName`:                       "P",
		`var out = [];
		 ['<div>', '0div', 'di v', 'di<v', '-div', '.div', 'form\0div'].forEach(function (n) {
		   try { document.createElement(n); out.push('none'); } catch (e) { out.push(e.code); } });
		 out.join()`: "5,5,5,5,5,5,5",
		`var out = [];
		 [['0div', null], ['di<v', 'http://example.com/'], [':div', null], ['d:iv', null], ['xml:test', 'http://example.com/'],
		  ['xmlns:test', 'http://example.com/'], ['x:test', 'http://www.w3.org/2000/xmlns/'], ['xmlns:test', 'http://www.w3.org/2000/xmlns/']].forEach(function (a) {
		   try { document.createElementNS(a[1], a[0]); out.push('none'); } catch (e) { out.push(e.code); } });
		 out.join()`: "5,5,14,14,14,14,14,none",
		`var e; try { document.body.appendChild(document.documentElement); } catch (x) { e = x; }
		 [e instanceof DOMException, e.code, e.HIERARCHY_REQUEST_ERR, DOMException.INVALID_ACCESS_ERR, e.NAMESPACE_ERR, e.name].join()`: "true,3,3,15,14,HierarchyRequestError",
		`var e; try { document.appendChild(document.createElement('p')); } catch (x) { e = x; } e.code`:                  "3",
		`var e; try { document.appendChild(document.createTextNode('p')); } catch (x) { e = x; } e.code`:                 "3",
		`[document.DOCUMENT_FRAGMENT_NODE, document.body.COMMENT_NODE, document.createTextNode('').ELEMENT_NODE].join()`: "11,8,1",
		`var n = 0; document.body.addEventListener('test', function (e) { n += e.detail; });
		 var ev = document.createEvent('UIEvents'); ev.initUIEvent('test', true, false, null, 6);
		 document.body.appendChild(document.createTextNode('t')).dispatchEvent(ev); n`: "6",
		`try { document.createEvent('NoSuchEvents'); 'none' } catch (e) { e.name }`: "NotSupportedError",
	} {
		if got := eval(t, p, code); got != want {
			t.Errorf("%s:\ngot  %q\nwant %q", strings.TrimSpace(code), got, want)
		}
	}
}
