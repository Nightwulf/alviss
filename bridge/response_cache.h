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

// CachedResponse is the retained document of a response with its highlighter,
// fold regions and scroll position (RSP-035).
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
    // size and lines are the length and number of lines of the displayed text.
    qint64 size = 0;
    qint64 lines = 1;
    int vertical = 0;
    int horizontal = 0;
    int cursor = 0;
};

// ResponseCache retains documents up to a total text length, discarding the
// least recently shown first (RSP-036). discard releases leaving entries;
// changed is called after every change (PLAT-018).
class ResponseCache {
public:
    ResponseCache(std::function<void(CachedResponse &)> discard, std::function<void()> changed) : discard(std::move(discard)), changed(std::move(changed)) {}

    // count, size and maximum describe the entries and their limit.
    qint64 count() const {
        return static_cast<qint64>(entries.size());
    }

    qint64 size() const {
        return total;
    }

    qint64 maximum() const {
        return limit;
    }

    // setLimit sets the total text length and trims at once.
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

    // take moves the entry of key into entry and reports whether there was one.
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

    // takeAll removes all entries for destruction, without calling changed.
    std::list<CachedResponse> takeAll() {
        total = 0;
        return std::exchange(entries, {});
    }

private:
    // trim discards the least recently shown entries beyond the limit.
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
