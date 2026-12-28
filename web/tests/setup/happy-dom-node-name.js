// happy-dom defines Node.prototype.nodeName as returning '' and overrides it on subclasses,
// whereas DOMPurify >=3.4.7 caches Node.prototype's nodeName getter to guard against DOM clobbering.
// Shim Node.prototype.nodeName in Vitest to match the W3C DOM spec when happy-dom returns ''.
if (typeof Node !== 'undefined' && typeof Element !== 'undefined' && typeof document !== 'undefined') {
  const nodeNameDescriptor = Object.getOwnPropertyDescriptor(Node.prototype, 'nodeName');
  const elementNameGetter = Object.getOwnPropertyDescriptor(Element.prototype, 'nodeName')?.get;
  if (nodeNameDescriptor?.get && nodeNameDescriptor.get.call(document.createElement('div')) === '') {
    const nodeTypeGetter = Object.getOwnPropertyDescriptor(Node.prototype, 'nodeType')?.get;
    const origGetter = nodeNameDescriptor.get;
    Object.defineProperty(Node.prototype, 'nodeName', {
      configurable: true,
      enumerable: true,
      get() {
        const type = nodeTypeGetter ? nodeTypeGetter.call(this) : this.nodeType;
        switch (type) {
          case 1:
            return elementNameGetter ? elementNameGetter.call(this) : '';
          case 2:
            return this.name || '';
          case 3:
            return '#text';
          case 4:
            return '#cdata-section';
          case 7:
            return this.target || '';
          case 8:
            return '#comment';
          case 9:
            return '#document';
          case 10:
            return this.name || '';
          case 11:
            return '#document-fragment';
          default:
            return origGetter.call(this);
        }
      },
    });
  }
}
