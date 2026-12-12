#ifndef ALVISS_RESPONSE_CACHE_H
#define ALVISS_RESPONSE_CACHE_H

#include "bridge_internal.h"

#include <cstdint>
#include <functional>
#include <list>
#include <unordered_set>
#include <utility>

class QTextDocument;

namespace bridge_internal {

class SyntaxHighlighter;

// CachedResponse is the finished document of a response shown before,
// together with everything the response view needs to show it again
// without loading or highlighting it again: its highlighter, its fold
// regions and its scroll position (RSP-035).
struct CachedResponse {
    // key identifies the response, see bridge_show_response in bridge.h.
    int64_t key = 0;
    QTextDocument *document = nullptr;
    SyntaxHighlighter *highlighter = nullptr;
    // handle references the Go response source of the document.
    uintptr_t handle = 0;
    Language language = Language::Text;
    bool viewAll = false;
    std::unordered_set<int> collapsed;
    // size is the length of the displayed text in bytes, lines its number
    // of lines.
    qint64 size = 0;
    qint64 lines = 1;
    int vertical = 0;
    int horizontal = 0;
    int cursor = 0;
};

// ResponseCache keeps the documents of the responses shown before up to a
// total length of displayed text and discards the least recently shown
// ones first (RSP-036). The response shown is not in the cache. Entries
// leaving the cache are passed to discard, which releases them; changed is
// called after every change of the entries or the limit (PLAT-018).
class ResponseCache {
public:
    ResponseCache(std::function<void(CachedResponse &)> discard, std::function<void()> changed) : discard(std::move(discard)), changed(std::move(changed)) {}

    // count returns the number of entries, size the total length of their
    // displayed text in bytes and maximum the limit of that length.
    qint64 count() const {
        return static_cast<qint64>(entries.size());
    }

    qint64 size() const {
        return total;
    }

    qint64 maximum() const {
        return limit;
    }

    // setLimit sets the total length of displayed text in bytes and
    // discards entries at once if they exceed it.
    void setLimit(qint64 bytes) {
        limit = bytes;
        trim();
        changed();
    }

    // put keeps entry as the most recently shown one.
    void put(CachedResponse entry) {
        total += entry.size;
        entries.push_front(std::move(entry));
        trim();
        changed();
    }

    // take moves the entry of key out of the cache into entry, for showing
    // it, and reports whether there was one.
    bool take(int64_t key, CachedResponse *entry) {
        for (auto it = entries.begin(); it != entries.end(); ++it) {
            if (it->key == key) {
                total -= it->size;
                *entry = std::move(*it);
                entries.erase(it);
                changed();
                return true;
            }
        }
        return false;
    }

    // remove discards the entries of keys (RSP-037).
    void remove(const std::unordered_set<int64_t> &keys) {
        for (auto it = entries.begin(); it != entries.end();) {
            if (keys.count(it->key) == 0) {
                ++it;
                continue;
            }
            total -= it->size;
            discard(*it);
            it = entries.erase(it);
        }
        changed();
    }

    // clear discards all entries.
    void clear() {
        while (!entries.empty()) {
            dropLast();
        }
        changed();
    }

    // takeAll removes all entries without discarding them, for releasing
    // them when the view is destroyed; changed is not called, because the
    // status bar may already be gone.
    std::list<CachedResponse> takeAll() {
        total = 0;
        return std::exchange(entries, {});
    }

private:
    // trim discards the least recently shown entries while the total
    // exceeds the limit.
    void trim() {
        while (total > limit && !entries.empty()) {
            dropLast();
        }
    }

    void dropLast() {
        total -= entries.back().size;
        discard(entries.back());
        entries.pop_back();
    }

    std::function<void(CachedResponse &)> discard;
    std::function<void()> changed;
    // entries are ordered from the most to the least recently shown.
    std::list<CachedResponse> entries;
    qint64 total = 0;
    qint64 limit = 32 * 1024 * 1024;
};

} // namespace bridge_internal

#endif
