// One record per page. The PDF fingerprint also isolates a replaced file at the same URL.
export function writingStore(key, signal) {
  const ready = new Promise((resolve, reject) => {
    const open = indexedDB.open('desk-handwriting', 1);
    open.onupgradeneeded = () => open.result.createObjectStore('pages');
    open.onerror = () => reject(open.error);
    open.onsuccess = () => resolve(open.result);
  });
  ready.then(db => {
    if (signal.aborted) db.close();
    else signal.addEventListener('abort', () => db.close(), { once: true });
  }, () => {});
  return async (page, strokes) => {
    const db = await ready;
    return new Promise((resolve, reject) => {
      const tx = db.transaction('pages', strokes ? 'readwrite' : 'readonly');
      const store = tx.objectStore('pages');
      const id = [key, page];
      const request = !strokes ? store.get(id) : strokes.length ? store.put(strokes, id) : store.delete(id);
      tx.oncomplete = () => resolve(request.result);
      tx.onabort = () => reject(tx.error);
      // Send the write immediately, even if the tab reloads right after pen-up.
      if (strokes) tx.commit?.();
    });
  };
}
