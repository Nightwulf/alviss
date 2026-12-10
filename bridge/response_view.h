#ifndef ALVISS_RESPONSE_VIEW_H
#define ALVISS_RESPONSE_VIEW_H

#include "_cgo_export.h"
#include "bridge_internal.h"

#include <QContextMenuEvent>
#include <QElapsedTimer>
#include <QFontDatabase>
#include <QJsonArray>
#include <QJsonObject>
#include <QMenu>
#include <QMouseEvent>
#include <QPaintEvent>
#include <QPainter>
#include <QPalette>
#include <QPlainTextEdit>
#include <QScrollBar>
#include <QStyle>
#include <QStyleOption>
#include <QSyntaxHighlighter>
#include <QTextBlock>
#include <QTextCharFormat>
#include <QTextCursor>
#include <QTextLayout>
#include <QTimer>

#include <algorithm>
#include <cstdlib>
#include <unordered_set>
#include <vector>

namespace bridge_internal {

// SyntaxHighlighter highlights the response view (RSP-034).
class SyntaxHighlighter : public QSyntaxHighlighter {
public:
    explicit SyntaxHighlighter(QTextDocument *document) : QSyntaxHighlighter(document) {}

    void setLanguage(Language language) {
        if (language != currentLanguage) {
            currentLanguage = language;
            rehighlight();
        }
    }

protected:
    void highlightBlock(const QString &text) override {
        int state = previousBlockState();
        for (const SyntaxFormat &format : syntaxFormats(text, currentLanguage, &state)) {
            QTextCharFormat character;
            character.setForeground(format.color);
            setFormat(static_cast<int>(format.start), static_cast<int>(format.length), character);
        }
        setCurrentBlockState(state);
    }

private:
    Language currentLanguage = Language::Text;
};

// The response view loads the displayed text from Go in portions, so that
// the event loop keeps running. The size of the portions adapts to the time
// inserting takes, so that each portion keeps the UI thread busy for about
// loadBudget only, also on slow machines. Texts above highlightLimit are not
// highlighted.
constexpr qint64 initialChunkSize = 64 * 1024;
constexpr qint64 minimumChunkSize = 4 * 1024;
constexpr qint64 maximumChunkSize = 1024 * 1024;
constexpr qint64 loadBudget = 40;
// FoldMargin is the margin of the response view with line numbers and fold
// markers (RSP-018).
class FoldMargin : public QWidget {
public:
    explicit FoldMargin(ResponseView *view);

    QSize sizeHint() const override;

protected:
    void paintEvent(QPaintEvent *event) override;
    void mousePressEvent(QMouseEvent *event) override;

private:
    ResponseView *view;
};

// ResponseView shows the displayed text of a response body, which stays in
// Go, and folds it by hiding text blocks (RSP-015 to RSP-026). Lines are text
// blocks, counted from 0.
class ResponseView : public QPlainTextEdit {
public:
    ResponseView() {
        margin = new FoldMargin(this);
        setReadOnly(true);
        setUndoRedoEnabled(false);
        setFont(QFontDatabase::systemFont(QFontDatabase::FixedFont));
        highlighter = new SyntaxHighlighter(document());
        // The highlighter belongs to the view, not to a document, because
        // documents are replaced.
        highlighter->setParent(this);
        QObject::connect(this, &QPlainTextEdit::updateRequest, this, [this](const QRect &area, int scrolled) {
            if (scrolled != 0) {
                margin->scroll(0, scrolled);
            } else {
                margin->update(0, area.y(), margin->width(), area.height());
            }
        });
        updateMarginWidth();
    }

    ~ResponseView() override {
        release();
        releaseSearch();
    }

    // show shows the text of source, which may be 0, completely if all
    // holds. Without restore, all fold regions are expanded and the
    // beginning is shown (RSP-031). Otherwise the collapsed fold regions and
    // the top line of restore, as returned by state, are applied once the
    // text is loaded, and a search does not expand them until the user
    // changes it (RSP-032). Ownership of source passes to the view, which
    // releases the previous one.
    void show(uintptr_t source, Language language, bool all, const QJsonObject &restore) {
        release();
        handle = source;
        highlighter->setLanguage(language);
        load(all);
        pendingRestore = restore;
        keepFolds = !restore.isEmpty();
    }

    // state returns the collapsed fold regions, the top line and the view
    // all setting as the user left them, or those still to be applied while
    // loading, for showing the response again later (RSP-032). It is empty
    // while no text is shown.
    QJsonObject state() const {
        if (!pendingRestore.isEmpty()) {
            return pendingRestore;
        }
        if (handle == 0) {
            return {};
        }
        std::vector<int> lines(collapsed.begin(), collapsed.end());
        std::sort(lines.begin(), lines.end());
        QJsonArray folded;
        for (const int line : lines) {
            folded.append(line);
        }
        return {{QStringLiteral("all"), viewAll}, {QStringLiteral("collapsed"), folded}, {QStringLiteral("top"), firstVisibleBlock().blockNumber()}};
    }

    // keepCollapsed decides whether a search may expand fold regions
    // restored by show (RSP-032, SRCH-009, SRCH-010).
    void keepCollapsed(bool keep) {
        keepFolds = keep;
    }

    // load loads the displayed text again, completely if all holds (RSP-024).
    void load(bool all) {
        ++generation;
        releaseSearch();
        viewAll = all;
        pendingRestore = QJsonObject();
        keepFolds = false;
        collapsed.clear();
        foldsReady = false;
        highlighter->setDocument(nullptr);
        replaceDocument();
        position = 0;
        size = handle != 0 ? bridgeResponseSize(handle, all ? 1 : 0) : 0;
        // The margin fits the line numbers of the whole text from the start,
        // so that it never widens while loading, which would lay out the
        // whole text again.
        lines = handle != 0 ? bridgeResponseLineCount(handle, all ? 1 : 0) : 1;
        updateMarginWidth();
        chunkSize = initialChunkSize;
        loading = size > 0;
        highlighter->setDocument(size <= highlightLimit ? document() : nullptr);
        // Even the first portion is loaded through the event loop, so that
        // showing a response returns at once.
        if (loading) {
            const int current = generation;
            QTimer::singleShot(0, this, [this, current]() { loadNext(current); });
        }
        margin->update();
    }

    bool isLoading() const {
        return loading;
    }

    // rehighlight highlights the text again, for example after the colors
    // changed.
    void rehighlight() {
        if (highlighter->document() != nullptr) {
            highlighter->rehighlight();
        }
    }

    // foldAt reports whether a fold region starts at line and stores its last
    // line and fold level. Fold regions are available once loading finished.
    bool foldAt(int line, int *last, int *level) const {
        if (!foldsReady || handle == 0) {
            return false;
        }
        int64_t end = 0;
        int depth = 0;
        if (bridgeResponseFoldAt(handle, line, viewAll ? 1 : 0, &end, &depth) == 0) {
            return false;
        }
        *last = static_cast<int>(end);
        *level = depth;
        return true;
    }

    bool isCollapsed(int line) const {
        return collapsed.count(line) > 0;
    }

    // clickFold handles a click on the fold marker at line: the left button
    // toggles the fold region (RSP-019), the right button collapses or
    // expands all fold regions of its level (RSP-020, RSP-021). It reports
    // false if no fold region starts at line.
    bool clickFold(int line, bool right) {
        int last = 0;
        int level = 0;
        if (!foldAt(line, &last, &level)) {
            return false;
        }
        const bool expand = isCollapsed(line);
        if (!right) {
            expand ? expandRegion(line, last) : collapseRegion(line, last);
            refresh();
            return true;
        }
        size_t count = 0;
        int64_t *lines = bridgeResponseFoldsOfLevel(handle, level, viewAll ? 1 : 0, &count);
        for (size_t idx = 0; idx + 1 < count; idx += 2) {
            const int first = static_cast<int>(lines[idx]);
            const int end = static_cast<int>(lines[idx + 1]);
            expand ? expandRegion(first, end) : collapseRegion(first, end);
        }
        std::free(lines);
        refresh();
        return true;
    }

    int marginWidth() const {
        int digits = 1;
        for (qint64 count = qMax<qint64>(1, lines); count >= 10; count /= 10) {
            ++digits;
        }
        return 3 * spacing() + fontMetrics().horizontalAdvance(QLatin1Char('9')) * digits + markerSize();
    }

    int spacing() const {
        return 4;
    }

    int markerSize() const {
        return fontMetrics().height();
    }

    void paintMargin(QPaintEvent *event) {
        QPainter painter(margin);
        painter.fillRect(event->rect(), palette().color(QPalette::AlternateBase));
        painter.setPen(palette().color(QPalette::PlaceholderText));
        const int numberWidth = margin->width() - 2 * spacing() - markerSize();
        QTextBlock block = firstVisibleBlock();
        qreal top = blockBoundingGeometry(block).translated(contentOffset()).top();
        while (block.isValid() && top <= event->rect().bottom()) {
            const qreal height = blockBoundingRect(block).height();
            if (block.isVisible() && top + height >= event->rect().top()) {
                const int line = block.blockNumber();
                const int lineTop = static_cast<int>(top);
                const int lineHeight = fontMetrics().height();
                painter.drawText(0, lineTop, numberWidth, lineHeight, Qt::AlignRight, QString::number(line + 1));
                int last = 0;
                int level = 0;
                if (foldAt(line, &last, &level)) {
                    QStyleOption option;
                    option.initFrom(margin);
                    option.rect = QRect(numberWidth + spacing(), lineTop, markerSize(), lineHeight);
                    style()->drawPrimitive(isCollapsed(line) ? QStyle::PE_IndicatorArrowRight : QStyle::PE_IndicatorArrowDown, &option, &painter, margin);
                }
            }
            block = block.next();
            top += height;
        }
    }

    // setSearch highlights the matches of source, which may be 0, and expands
    // the fold regions starting at the lines of folds (SRCH-009, SRCH-010).
    // Ownership of source passes to the view, which releases the previous
    // one.
    void setSearch(uintptr_t source, const std::vector<int> &folds) {
        releaseSearch();
        searchHandle = source;
        bool expanded = false;
        for (const int first : keepFolds ? std::vector<int>() : folds) {
            int last = 0;
            int level = 0;
            if (isCollapsed(first) && foldAt(first, &last, &level)) {
                expandRegion(first, last);
                expanded = true;
            }
        }
        if (expanded) {
            refresh();
        }
        viewport()->update();
    }

    // goToMatch selects the match at index, expanding the fold regions that
    // hide it, and returns its line, or -1 if there is none. A match not yet
    // loaded is selected once loading finished.
    int goToMatch(int index) {
        pendingMatch = -1;
        int64_t line = 0;
        int64_t column = 0;
        int64_t endLine = 0;
        int64_t endColumn = 0;
        if (searchHandle == 0 || bridgeSearchMatch(searchHandle, index, &line, &column, &endLine, &endColumn) == 0) {
            return -1;
        }
        currentMatch = index;
        if (endLine >= document()->blockCount() && loading) {
            pendingMatch = index;
            viewport()->update();
            return static_cast<int>(line);
        }
        size_t count = 0;
        int64_t *folds = bridgeSearchFolds(searchHandle, index, viewAll ? 1 : 0, &count);
        for (size_t idx = 0; idx < count; ++idx) {
            int last = 0;
            int level = 0;
            const int first = static_cast<int>(folds[idx]);
            if (isCollapsed(first) && foldAt(first, &last, &level)) {
                expandRegion(first, last);
            }
        }
        std::free(folds);
        refresh();
        QTextCursor cursor(document());
        cursor.setPosition(positionAt(static_cast<int>(line), static_cast<int>(column)));
        cursor.setPosition(positionAt(static_cast<int>(endLine), static_cast<int>(endColumn)), QTextCursor::KeepAnchor);
        setTextCursor(cursor);
        centerCursor();
        viewport()->update();
        return static_cast<int>(line);
    }

    // lineAt returns the line shown at the vertical position y of the
    // viewport.
    // highlighted reports whether the syntax of the text is highlighted
    // (RSP-003).
    bool highlighted() const {
        return highlighter->document() != nullptr;
    }

    int lineAt(int y) const {
        return cursorForPosition(QPoint(0, y)).blockNumber();
    }

    // contextMenu returns the context menu for a click at position: Copy and
    // Select all, and for JSON bodies Use as action source (CHN-012).
    QMenu *contextMenu(const QPoint &position);

protected:
    void contextMenuEvent(QContextMenuEvent *event) override {
        QMenu *menu = contextMenu(event->pos());
        menu->exec(event->globalPos());
        delete menu;
    }

    // paintEvent paints the text and then the matches of the search on the
    // visible lines over it, so that only those are asked for.
    void paintEvent(QPaintEvent *event) override {
        QPlainTextEdit::paintEvent(event);
        if (searchHandle == 0) {
            return;
        }
        QTextBlock block = firstVisibleBlock();
        if (!block.isValid()) {
            return;
        }
        const QPointF offset = contentOffset();
        const int height = viewport()->height();
        QTextBlock last = block;
        while (last.next().isValid() && blockBoundingGeometry(last.next()).translated(offset).top() <= height) {
            last = last.next();
        }
        size_t count = 0;
        int64_t *segments = bridgeSearchSegments(searchHandle, block.blockNumber(), last.blockNumber(), &count);
        QPainter painter(viewport());
        QColor color = darkPalette() ? QColor(0xe0, 0xc0, 0x40) : QColor(0xff, 0xd0, 0x00);
        color.setAlpha(110);
        QColor current = darkPalette() ? QColor(0xff, 0x80, 0x20) : QColor(0xff, 0x8c, 0x00);
        current.setAlpha(150);
        for (size_t idx = 0; idx + 3 < count; idx += 4) {
            while (block.isValid() && block.blockNumber() < segments[idx]) {
                block = block.next();
            }
            if (!block.isValid() || !block.isVisible() || block.layout() == nullptr) {
                continue;
            }
            const int length = block.length() - 1;
            const int start = static_cast<int>(qMin<int64_t>(segments[idx + 1], length));
            const int end = segments[idx + 2] < 0 ? length : static_cast<int>(qMin<int64_t>(segments[idx + 2], length));
            const QRectF bounds = blockBoundingGeometry(block).translated(offset);
            const QTextLayout *layout = block.layout();
            for (int number = 0; number < layout->lineCount(); ++number) {
                const QTextLine textLine = layout->lineAt(number);
                const int from = qMax(start, textLine.textStart());
                const int to = qMin(end, textLine.textStart() + textLine.textLength());
                if (from >= to && !(start == end && from == to)) {
                    continue;
                }
                const qreal left = textLine.cursorToX(from);
                const qreal right = from < to ? textLine.cursorToX(to) : left + 2;
                const QRectF area(bounds.left() + left, bounds.top() + textLine.y(), right - left, textLine.height());
                painter.fillRect(area, segments[idx + 3] == currentMatch ? current : color);
            }
        }
        std::free(segments);
    }

    void resizeEvent(QResizeEvent *event) override {
        QPlainTextEdit::resizeEvent(event);
        const QRect area = contentsRect();
        margin->setGeometry(QRect(area.left(), area.top(), marginWidth(), area.height()));
    }

private:
    // positionAt returns the document position of a column of a line,
    // limited to the line.
    int positionAt(int line, int column) const {
        const QTextBlock block = document()->findBlockByNumber(line);
        if (!block.isValid()) {
            return document()->characterCount() - 1;
        }
        return block.position() + qBound(0, column, block.length() - 1);
    }

    void releaseSearch() {
        if (searchHandle != 0) {
            bridgeSearchRelease(searchHandle);
            searchHandle = 0;
        }
        currentMatch = -1;
        pendingMatch = -1;
        viewport()->update();
    }

    void release() {
        ++generation;
        if (handle != 0) {
            bridgeResponseRelease(handle);
            handle = 0;
        }
    }

    // updateMarginWidth widens or narrows the margin when the number of
    // digits of the line numbers changes, and only then, because changing
    // the viewport margins lays out the text again.
    void updateMarginWidth() {
        const int width = marginWidth();
        if (width == currentMarginWidth) {
            return;
        }
        currentMarginWidth = width;
        setViewportMargins(width, 0, 0, 0);
        const QRect area = contentsRect();
        margin->setGeometry(QRect(area.left(), area.top(), width, area.height()));
    }

    void loadNext(int current) {
        if (current != generation || handle == 0) {
            return;
        }
        QElapsedTimer timer;
        timer.start();
        size_t length = 0;
        char *data = bridgeResponseRead(handle, position, chunkSize, &length);
        if (length > 0) {
            QTextCursor cursor(document());
            cursor.movePosition(QTextCursor::End);
            cursor.insertText(QString::fromUtf8(data, static_cast<qsizetype>(length)));
        }
        std::free(data);
        position += static_cast<qint64>(length);
        const qint64 elapsed = timer.elapsed();
        if (elapsed > loadBudget) {
            chunkSize = qMax(minimumChunkSize, chunkSize / 2);
        } else if (elapsed < loadBudget / 4) {
            chunkSize = qMin(maximumChunkSize, chunkSize * 2);
        }
        if (length > 0 && position < size) {
            QTimer::singleShot(0, this, [this, current]() { loadNext(current); });
            return;
        }
        loading = false;
        foldsReady = true;
        applyRestore();
        margin->update();
        if (pendingMatch >= 0) {
            goToMatch(pendingMatch);
        }
    }

    // replaceDocument shows a new, empty document. A large old document would
    // block the UI thread while it is cleared or deleted, so it is taken
    // apart in portions through the event loop instead.
    void replaceDocument() {
        QTextDocument *old = document();
        if (old->characterCount() <= 1) {
            return;
        }
        auto *fresh = new QTextDocument(this);
        fresh->setDocumentLayout(new QPlainTextDocumentLayout(fresh));
        fresh->setDefaultFont(old->defaultFont());
        // The text control deletes a document it owns when it is replaced, so
        // the view takes the old one over first.
        old->setParent(this);
        setDocument(fresh);
        QTimer::singleShot(0, this, [this, old]() { dispose(old, initialChunkSize); });
    }

    // dispose removes a portion from the end of a document that is no longer
    // shown and deletes it once it is small.
    void dispose(QTextDocument *old, qint64 portion) {
        const qint64 count = old->characterCount();
        if (count <= portion) {
            delete old;
            return;
        }
        QElapsedTimer timer;
        timer.start();
        QTextCursor cursor(old);
        cursor.setPosition(static_cast<int>(count - 1 - portion));
        cursor.movePosition(QTextCursor::End, QTextCursor::KeepAnchor);
        cursor.removeSelectedText();
        const qint64 elapsed = timer.elapsed();
        if (elapsed > loadBudget) {
            portion = qMax(minimumChunkSize, portion / 2);
        } else if (elapsed < loadBudget / 4) {
            portion = qMin(maximumChunkSize, portion * 2);
        }
        QTimer::singleShot(0, this, [this, old, portion]() { dispose(old, portion); });
    }

    // applyRestore collapses the fold regions of the state to restore and
    // scrolls its top line to the top of the view (RSP-032).
    void applyRestore() {
        if (pendingRestore.isEmpty()) {
            return;
        }
        const QJsonObject restore = pendingRestore;
        pendingRestore = QJsonObject();
        for (const QJsonValue &value : restore[QStringLiteral("collapsed")].toArray()) {
            int last = 0;
            int level = 0;
            const int first = value.toInt();
            if (foldAt(first, &last, &level)) {
                collapseRegion(first, last);
            }
        }
        refresh();
        QTextBlock block = document()->findBlockByNumber(restore[QStringLiteral("top")].toInt());
        while (block.isValid() && !block.isVisible()) {
            block = block.previous();
        }
        if (!block.isValid()) {
            return;
        }
        // Scrolling to the end first and then to the line puts it at the top.
        setTextCursor(QTextCursor(block));
        verticalScrollBar()->setValue(verticalScrollBar()->maximum());
        ensureCursorVisible();
    }

    // collapseRegion hides the lines of a fold region after its first.
    void collapseRegion(int first, int last) {
        if (!collapsed.insert(first).second) {
            return;
        }
        QTextBlock block = document()->findBlockByNumber(first + 1);
        for (int line = first + 1; block.isValid() && line <= last; ++line) {
            block.setVisible(false);
            block = block.next();
        }
    }

    // expandRegion shows the lines of a fold region again, except those of
    // nested fold regions that stay collapsed.
    void expandRegion(int first, int last) {
        if (collapsed.erase(first) == 0) {
            return;
        }
        QTextBlock block = document()->findBlockByNumber(first + 1);
        for (int line = first + 1; block.isValid() && line <= last;) {
            block.setVisible(true);
            int nestedLast = 0;
            int level = 0;
            if (isCollapsed(line) && foldAt(line, &nestedLast, &level)) {
                while (block.isValid() && line < nestedLast) {
                    block = block.next();
                    ++line;
                }
            }
            block = block.next();
            ++line;
        }
    }

    // refresh lays out the text again after lines were hidden or shown and
    // keeps the cursor on a visible line.
    void refresh() {
        document()->markContentsDirty(0, document()->characterCount());
        QTextCursor cursor = textCursor();
        QTextBlock block = cursor.block();
        while (block.isValid() && !block.isVisible()) {
            block = block.previous();
        }
        if (block.isValid() && block != cursor.block()) {
            cursor.setPosition(block.position());
            setTextCursor(cursor);
        }
        viewport()->update();
        margin->update();
    }

    FoldMargin *margin = nullptr;
    int currentMarginWidth = -1;
    SyntaxHighlighter *highlighter = nullptr;
    uintptr_t handle = 0;
    bool viewAll = false;
    bool loading = false;
    bool foldsReady = false;
    int generation = 0;
    qint64 position = 0;
    qint64 size = 0;
    // lines is the number of lines of the displayed text.
    qint64 lines = 1;
    qint64 chunkSize = initialChunkSize;
    // collapsed holds the first lines of the collapsed fold regions.
    std::unordered_set<int> collapsed;
    // pendingRestore is the state to apply once loaded; keepFolds keeps a
    // search from expanding the restored fold regions (RSP-032).
    QJsonObject pendingRestore;
    bool keepFolds = false;
    // searchHandle references the search result shown, currentMatch the
    // selected match and pendingMatch a match to select once loaded.
    uintptr_t searchHandle = 0;
    int currentMatch = -1;
    int pendingMatch = -1;
};

} // namespace bridge_internal

#endif
