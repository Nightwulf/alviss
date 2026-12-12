#ifndef ALVISS_TEMPLATE_EDIT_H
#define ALVISS_TEMPLATE_EDIT_H

#include "bridge_internal.h"

#include <QAbstractItemModel>
#include <QAbstractItemView>
#include <QApplication>
#include <QCompleter>
#include <QContextMenuEvent>
#include <QHelpEvent>
#include <QKeyEvent>
#include <QLineEdit>
#include <QMenu>
#include <QMimeData>
#include <QPainter>
#include <QPalette>
#include <QPlainTextEdit>
#include <QRegularExpression>
#include <QScrollBar>
#include <QSignalBlocker>
#include <QStringListModel>
#include <QStyle>
#include <QStyledItemDelegate>
#include <QSyntaxHighlighter>
#include <QTextCharFormat>
#include <QTextCursor>
#include <QTextLayout>
#include <QTimer>
#include <QToolTip>

#include <algorithm>
#include <functional>
#include <vector>

namespace bridge_internal {

// TemplateHighlighter highlights the template expressions of an editor
// (TPL-014). Where the editor holds a JSON or XML body, it applies the syntax
// colors first and the expressions over them (HTTP-031); two highlighters on
// one document would overwrite each other.
class TemplateHighlighter : public QSyntaxHighlighter {
public:
    using QSyntaxHighlighter::QSyntaxHighlighter;

    void setLanguage(Language language) {
        if (language != currentLanguage) {
            currentLanguage = language;
            rehighlight();
        }
    }

    Language language() const {
        return currentLanguage;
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
        for (const TemplateSpan &span : templateSpans(text)) {
            setFormat(span.start, span.length, spanFormat(span));
        }
    }

private:
    Language currentLanguage = Language::Text;
};

// TemplateEdit edits a template. It highlights expressions, shows their
// values when the user points at them and completes namespaces and names
// after an opening (TPL-014 to TPL-016). A single-line TemplateEdit behaves
// like a line edit.
class TemplateEdit : public QPlainTextEdit {
public:
    explicit TemplateEdit(bool singleLine, QWidget *parent = nullptr) : QPlainTextEdit(parent), singleLine(singleLine) {
        highlighter = new TemplateHighlighter(document());
        setLineWrapMode(QPlainTextEdit::NoWrap);
        if (singleLine) {
            setTabChangesFocus(true);
            setHorizontalScrollBarPolicy(Qt::ScrollBarAlwaysOff);
            setVerticalScrollBarPolicy(Qt::ScrollBarAlwaysOff);
            setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
            const int height = QLineEdit().sizeHint().height();
            document()->setDocumentMargin(qMax(1, (height - fontMetrics().height() - 2 * frameWidth()) / 2));
            setFixedHeight(height);
        }
        completer = new QCompleter(this);
        completionModel = new QStringListModel(completer);
        completer->setModel(completionModel);
        completer->setWidget(this);
        completer->setCompletionMode(QCompleter::UnfilteredPopupCompletion);
        QObject::connect(completer, QOverload<const QModelIndex &>::of(&QCompleter::activated), this,
                         [this](const QModelIndex &index) { insertCompletion(index.row()); });
        editors().push_back(this);
    }

    ~TemplateEdit() override {
        auto &list = editors();
        list.erase(std::remove(list.begin(), list.end(), this), list.end());
    }

    QString text() const {
        return toPlainText();
    }

    void setText(const QString &text) {
        setPlainText(text);
    }

    // setCompact lets the edit take any height, for editing in a table cell.
    void setCompact() {
        setFrameShape(QFrame::NoFrame);
        document()->setDocumentMargin(1);
        setMinimumHeight(0);
        setMaximumHeight(QWIDGETSIZE_MAX);
    }

    // setLanguage highlights the syntax of language below the template
    // expressions (HTTP-031).
    void setLanguage(Language language) {
        // Highlighting again changes formats only, not the text, so it does
        // not report a change of the text, which would mark the element
        // modified (WS-006).
        const QSignalBlocker blocker(this);
        highlighter->setLanguage(language);
    }

    Language language() const {
        return highlighter->language();
    }

    // rehighlightAll highlights all template editors again, after the
    // references they may contain have changed.
    static void rehighlightAll() {
        for (TemplateEdit *edit : editors()) {
            // See setLanguage.
            const QSignalBlocker blocker(edit);
            edit->highlighter->rehighlight();
        }
    }

    // returnPressed is called when the user presses Return in a single-line
    // edit.
    std::function<void()> returnPressed;
    // extendMenu adds entries to the context menu for a click at a position.
    std::function<void(QMenu *, const QPoint &)> extendMenu;

    // contextMenu returns the context menu for a click at position.
    QMenu *contextMenu(const QPoint &position) {
        QMenu *menu = createStandardContextMenu(position);
        if (extendMenu) {
            extendMenu(menu, position);
        }
        return menu;
    }

protected:
    void contextMenuEvent(QContextMenuEvent *event) override {
        QMenu *menu = contextMenu(event->pos());
        menu->exec(event->globalPos());
        delete menu;
    }

    void keyPressEvent(QKeyEvent *event) override {
        if (completer->popup()->isVisible()) {
            switch (event->key()) {
            case Qt::Key_Enter:
            case Qt::Key_Return:
            case Qt::Key_Escape:
            case Qt::Key_Tab:
            case Qt::Key_Backtab:
                event->ignore();
                return;
            default:
                break;
            }
        }
        if (singleLine && (event->key() == Qt::Key_Return || event->key() == Qt::Key_Enter)) {
            if (returnPressed) {
                returnPressed();
            } else {
                event->ignore();
            }
            return;
        }
        QPlainTextEdit::keyPressEvent(event);
        if (!event->text().isEmpty() || event->key() == Qt::Key_Backspace) {
            updateCompletion();
        } else {
            completer->popup()->hide();
        }
    }

    void insertFromMimeData(const QMimeData *source) override {
        if (singleLine && source->hasText()) {
            QString text = source->text();
            static const QRegularExpression lineBreaks(QStringLiteral("[\\r\\n]+"));
            text.replace(lineBreaks, QStringLiteral(" "));
            insertPlainText(text);
            return;
        }
        QPlainTextEdit::insertFromMimeData(source);
    }

    bool event(QEvent *event) override {
        if (event->type() == QEvent::ToolTip) {
            auto *help = static_cast<QHelpEvent *>(event);
            const QTextCursor cursor = cursorForPosition(help->pos());
            const QString block = cursor.block().text();
            QString text = templateHover(block, cursor.positionInBlock());
            if (text.isEmpty() && cursor.positionInBlock() > 0) {
                text = templateHover(block, cursor.positionInBlock() - 1);
            }
            if (text.isEmpty()) {
                QToolTip::hideText();
            } else {
                QToolTip::showText(help->globalPos(), text, this);
            }
            return true;
        }
        return QPlainTextEdit::event(event);
    }

private:
    static std::vector<TemplateEdit *> &editors() {
        static std::vector<TemplateEdit *> list;
        return list;
    }

    void updateCompletion() {
        const QTextCursor cursor = textCursor();
        const QString block = cursor.block().text();
        const int position = cursor.positionInBlock();
        if (!block.left(position).contains(QLatin1String("{{"))) {
            completer->popup()->hide();
            return;
        }
        completionItems = templateCompletions(block, position, &completionStart);
        if (completionItems.isEmpty()) {
            completer->popup()->hide();
            return;
        }
        QStringList labels;
        for (const Completion &item : completionItems) {
            labels.append(item.label);
        }
        completionModel->setStringList(labels);
        QRect area = cursorRect();
        area.setWidth(completer->popup()->sizeHintForColumn(0) + completer->popup()->verticalScrollBar()->sizeHint().width());
        completer->complete(area);
        completer->popup()->setCurrentIndex(completer->completionModel()->index(0, 0));
    }

    void insertCompletion(int row) {
        if (row < 0 || row >= completionItems.size()) {
            return;
        }
        const QString text = completionItems[row].text;
        QTextCursor cursor = textCursor();
        const int end = cursor.position();
        cursor.setPosition(cursor.block().position() + completionStart);
        cursor.setPosition(end, QTextCursor::KeepAnchor);
        cursor.insertText(text);
        setTextCursor(cursor);
        if (text.endsWith(QLatin1Char('.'))) {
            QTimer::singleShot(0, this, [this]() { updateCompletion(); });
        }
    }

    bool singleLine;
    TemplateHighlighter *highlighter = nullptr;
    QCompleter *completer = nullptr;
    QStringListModel *completionModel = nullptr;
    QList<Completion> completionItems;
    int completionStart = 0;
};

// TemplateDelegate shows and edits templates in table cells.
class TemplateDelegate : public QStyledItemDelegate {
public:
    using QStyledItemDelegate::QStyledItemDelegate;

    QWidget *createEditor(QWidget *parent, const QStyleOptionViewItem &, const QModelIndex &) const override {
        auto *edit = new TemplateEdit(true, parent);
        edit->setCompact();
        auto *self = const_cast<TemplateDelegate *>(this);
        edit->returnPressed = [self, edit]() {
            emit self->commitData(edit);
            emit self->closeEditor(edit, QAbstractItemDelegate::NoHint);
        };
        return edit;
    }

    void setEditorData(QWidget *editor, const QModelIndex &index) const override {
        auto *edit = static_cast<TemplateEdit *>(editor);
        edit->setText(index.data(Qt::EditRole).toString());
        edit->moveCursor(QTextCursor::End);
    }

    void setModelData(QWidget *editor, QAbstractItemModel *model, const QModelIndex &index) const override {
        model->setData(index, static_cast<TemplateEdit *>(editor)->text(), Qt::EditRole);
    }

    void updateEditorGeometry(QWidget *editor, const QStyleOptionViewItem &option, const QModelIndex &) const override {
        editor->setGeometry(option.rect);
    }

    void paint(QPainter *painter, const QStyleOptionViewItem &option, const QModelIndex &index) const override {
        QStyleOptionViewItem item(option);
        initStyleOption(&item, index);
        const QString text = item.text;
        const QList<TemplateSpan> spans = templateSpans(text);
        if (spans.isEmpty()) {
            QStyledItemDelegate::paint(painter, option, index);
            return;
        }
        item.text.clear();
        QStyle *style = item.widget != nullptr ? item.widget->style() : QApplication::style();
        style->drawControl(QStyle::CE_ItemViewItem, &item, painter, item.widget);
        const QRect area = textArea(item);
        QList<QTextLayout::FormatRange> ranges;
        for (const TemplateSpan &span : spans) {
            ranges.append({span.start, span.length, spanFormat(span)});
        }
        QTextLayout layout(text, item.font);
        layout.setFormats(ranges);
        const QTextLine line = layOut(layout);
        painter->save();
        painter->setClipRect(area);
        painter->setPen(item.palette.color(item.state & QStyle::State_Selected ? QPalette::HighlightedText : QPalette::Text));
        layout.draw(painter, QPointF(area.left(), area.top() + (area.height() - line.height()) / 2));
        painter->restore();
    }

    bool helpEvent(QHelpEvent *event, QAbstractItemView *view, const QStyleOptionViewItem &option, const QModelIndex &index) override {
        if (event->type() != QEvent::ToolTip) {
            return QStyledItemDelegate::helpEvent(event, view, option, index);
        }
        QStyleOptionViewItem item(option);
        initStyleOption(&item, index);
        QTextLayout layout(item.text, item.font);
        const QTextLine line = layOut(layout);
        const int position = line.xToCursor(event->pos().x() - textArea(item).left(), QTextLine::CursorOnCharacter);
        const QString text = templateHover(item.text, position);
        if (text.isEmpty()) {
            QToolTip::hideText();
        } else {
            QToolTip::showText(event->globalPos(), text, view);
        }
        return true;
    }

private:
    static QRect textArea(const QStyleOptionViewItem &item) {
        QStyle *style = item.widget != nullptr ? item.widget->style() : QApplication::style();
        const int margin = style->pixelMetric(QStyle::PM_FocusFrameHMargin, nullptr, item.widget) + 1;
        return style->subElementRect(QStyle::SE_ItemViewItemText, &item, item.widget).adjusted(margin, 0, -margin, 0);
    }

    static QTextLine layOut(QTextLayout &layout) {
        QTextOption textOption;
        textOption.setWrapMode(QTextOption::NoWrap);
        layout.setTextOption(textOption);
        layout.beginLayout();
        QTextLine line = layout.createLine();
        line.setLineWidth(1e6);
        layout.endLayout();
        return line;
    }
};

} // namespace bridge_internal

#endif
