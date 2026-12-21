// MyComic official plugin seed entry stub.
// In production, the native Go comic runtime registered via
// plugin.RegisterBuiltinFactory("comic", ...) handles execution.

export async function homeFeed(_cursor: string) {
  return { sections: [], has_more: false };
}

export async function browseCatalog(_q: { query?: string; page?: number }) {
  return { cards: [], page: 1, has_more: false };
}

export async function detail(_variantId: string) {
  throw new Error("ERR_UNSUPPORTED");
}

export async function episodes(_variantId: string, _offset: number, _limit: number) {
  return { episodes: [], offset: 0, limit: 0, total_count: 0, has_more: false };
}

export async function comicChapter(_bookId: string, _chapterId: string) {
  throw new Error("ERR_UNSUPPORTED");
}

export async function saveComicProgress(_progress: {
  book_id: string;
  chapter_id: string;
  chapter_title?: string;
  chapter_index?: number;
  page_index?: number;
  total_pages?: number;
  scroll_fraction?: number;
}) {
  throw new Error("ERR_UNSUPPORTED");
}
