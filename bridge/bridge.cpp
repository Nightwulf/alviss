#include "bridge.h"
#include "_cgo_export.h"

#include <QAbstractItemModel>
#include <QApplication>
#include <QAction>
#include <QCheckBox>
#include <QCloseEvent>
#include <QComboBox>
#include <QCompleter>
#include <QCoreApplication>
#include <QDateTime>
#include <QDialog>
#include <QDialogButtonBox>
#include <QDropEvent>
#include <QElapsedTimer>
#include <QFileDialog>
#include <QFileInfo>
#include <QFontDatabase>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QHelpEvent>
#include <QInputDialog>
#include <QInputMethodEvent>
#include <QIntValidator>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QKeyEvent>
#include <QLabel>
#include <QLineEdit>
#include <QListWidget>
#include <QLocale>
#include <QMainWindow>
#include <QContextMenuEvent>
#include <QMenu>
#include <QStatusBar>
#include <QMenuBar>
#include <QMessageBox>
#include <QMetaObject>
#include <QMimeData>
#include <QMouseEvent>
#include <QPaintEvent>
#include <QPainter>
#include <QPalette>
#include <QPixmap>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QRegularExpression>
#include <QScrollBar>
#include <QSignalBlocker>
#include <QSpinBox>
#include <QPointer>
#include <QFormLayout>
#include <QGroupBox>
#include <QSplitter>
#include <QStackedWidget>
#include <QStandardItemModel>
#include <QStringDecoder>
#include <QStringListModel>
#include <QStyle>
#include <QStyleHints>
#include <QStyleOption>
#include <QStyledItemDelegate>
#include <QSyntaxHighlighter>
#include <QTabWidget>
#include <QTableWidget>
#include <QTextBlock>
#include <QTextCharFormat>
#include <QTextCursor>
#include <QTextLayout>
#include <QThread>
#include <QTimer>
#include <QToolButton>
#include <QToolTip>
#include <QTreeView>
#include <QTreeWidget>
#include <QVBoxLayout>

#include <algorithm>
#include <climits>
#include <cstdlib>
#include <cstring>
#include <functional>
#include <iterator>
#include <memory>
#include <unordered_set>
#include <vector>

namespace {

// QApplication keeps references to argc and argv for its whole lifetime.
int argCount = 1;
char appName[] = "alviss";
char *argValues[] = {appName, nullptr};

enum class Language { Text, Json, Xml };

// HighlightColors are the syntax highlighting colors of the response view.
struct HighlightColors {
    QColor key;
    QColor string;
    QColor number;
    QColor literal;
    QColor comment;
};

bool darkPalette() {
    return QApplication::palette().color(QPalette::Base).lightness() < 128;
}

// highlightColors returns colors with readable contrast on the background of
// the current palette.
HighlightColors highlightColors() {
    if (darkPalette()) {
        return {QColor(0x6c, 0xb6, 0xff), QColor(0x7e, 0xe7, 0x87), QColor(0xf2, 0xa6, 0x5a),
                QColor(0xd2, 0xa8, 0xff), QColor(0x9a, 0x9a, 0x9a)};
    }
    return {QColor(0x1f, 0x5f, 0xbf), QColor(0x1a, 0x7f, 0x37), QColor(0x9a, 0x5b, 0x00),
            QColor(0x82, 0x40, 0xc0), QColor(0x6e, 0x6e, 0x6e)};
}

// applyDarkAppearance gives the whole user interface a dark color scheme
// (PLAT-008). Only the palette is set; the configured widget style stays in
// use.
void applyDarkAppearance() {
    const QColor window(0x2b, 0x2b, 0x2b);
    const QColor base(0x1e, 0x1e, 0x1e);
    const QColor text(0xe6, 0xe6, 0xe6);
    const QColor disabledText(0x80, 0x80, 0x80);
    const QColor button(0x35, 0x35, 0x35);
    QPalette palette;
    palette.setColor(QPalette::Window, window);
    palette.setColor(QPalette::WindowText, text);
    palette.setColor(QPalette::Base, base);
    palette.setColor(QPalette::AlternateBase, QColor(0x26, 0x26, 0x26));
    palette.setColor(QPalette::ToolTipBase, QColor(0x3a, 0x3a, 0x3a));
    palette.setColor(QPalette::ToolTipText, text);
    palette.setColor(QPalette::PlaceholderText, QColor(0x95, 0x95, 0x95));
    palette.setColor(QPalette::Text, text);
    palette.setColor(QPalette::Button, button);
    palette.setColor(QPalette::ButtonText, text);
    palette.setColor(QPalette::BrightText, QColor(0xff, 0x6b, 0x6b));
    palette.setColor(QPalette::Light, QColor(0x4a, 0x4a, 0x4a));
    palette.setColor(QPalette::Midlight, QColor(0x40, 0x40, 0x40));
    palette.setColor(QPalette::Mid, QColor(0x26, 0x26, 0x26));
    palette.setColor(QPalette::Dark, QColor(0x1a, 0x1a, 0x1a));
    palette.setColor(QPalette::Shadow, QColor(0x0a, 0x0a, 0x0a));
    palette.setColor(QPalette::Highlight, QColor(0x2f, 0x65, 0xca));
    palette.setColor(QPalette::HighlightedText, QColor(0xff, 0xff, 0xff));
    palette.setColor(QPalette::Link, QColor(0x6c, 0xb6, 0xff));
    palette.setColor(QPalette::LinkVisited, QColor(0xb4, 0x8e, 0xff));
    palette.setColor(QPalette::Disabled, QPalette::WindowText, disabledText);
    palette.setColor(QPalette::Disabled, QPalette::Text, disabledText);
    palette.setColor(QPalette::Disabled, QPalette::ButtonText, disabledText);
    palette.setColor(QPalette::Disabled, QPalette::Highlight, QColor(0x44, 0x44, 0x44));
    palette.setColor(QPalette::Disabled, QPalette::HighlightedText, disabledText);
    QApplication::setPalette(palette);
}

// SyntaxFormat is a part of a line in a syntax color.
struct SyntaxFormat {
    qsizetype start = 0;
    qsizetype length = 0;
    QColor color;
};

// Line states of the syntax rules: a line may end inside an XML comment.
constexpr int outsideComment = 0;
constexpr int insideComment = 1;

// addMatches adds the matches of pattern, or of its group, in text with color.
void addMatches(QList<SyntaxFormat> &formats, const QString &text, const QRegularExpression &pattern, const QColor &color, int group = 0) {
    auto matches = pattern.globalMatch(text);
    while (matches.hasNext()) {
        auto match = matches.next();
        formats.append({match.capturedStart(group), match.capturedLength(group), color});
    }
}

void addJsonFormats(QList<SyntaxFormat> &formats, const QString &text) {
    static const QRegularExpression literal(QStringLiteral("\\b(?:true|false|null)\\b"));
    static const QRegularExpression number(QStringLiteral("-?\\b\\d+(?:\\.\\d+)?(?:[eE][+-]?\\d+)?\\b"));
    static const QRegularExpression string(QStringLiteral("\"(?:[^\"\\\\]|\\\\.)*\""));
    static const QRegularExpression key(QStringLiteral("(\"(?:[^\"\\\\]|\\\\.)*\")\\s*:"));
    const HighlightColors colors = highlightColors();
    addMatches(formats, text, literal, colors.literal);
    addMatches(formats, text, number, colors.number);
    addMatches(formats, text, string, colors.string);
    addMatches(formats, text, key, colors.key, 1);
}

// addXmlFormats adds the XML formats of text and returns the state of the
// line, given that of the previous line.
int addXmlFormats(QList<SyntaxFormat> &formats, const QString &text, int previous) {
    static const QRegularExpression attribute(QStringLiteral("([A-Za-z_][\\w:.-]*)\\s*="));
    static const QRegularExpression value(QStringLiteral("\"[^\"]*\"|'[^']*'"));
    static const QRegularExpression tag(QStringLiteral("</?[A-Za-z_][\\w:.-]*|<\\?[\\w:.-]*|\\?>|/?>"));
    const HighlightColors colors = highlightColors();
    addMatches(formats, text, attribute, colors.literal, 1);
    addMatches(formats, text, value, colors.string);
    addMatches(formats, text, tag, colors.key);
    qsizetype start = previous == insideComment ? 0 : text.indexOf(QStringLiteral("<!--"));
    while (start >= 0) {
        const qsizetype end = text.indexOf(QStringLiteral("-->"), start);
        if (end < 0) {
            formats.append({start, text.length() - start, colors.comment});
            return insideComment;
        }
        formats.append({start, end + 3 - start, colors.comment});
        start = text.indexOf(QStringLiteral("<!--"), end + 3);
    }
    return outsideComment;
}

// syntaxFormats returns the syntax colors of a line of text in language, in
// the order to apply them, later ones over earlier ones (RSP-034, HTTP-031).
// state holds the state of the previous line and receives that of this line.
QList<SyntaxFormat> syntaxFormats(const QString &text, Language language, int *state) {
    QList<SyntaxFormat> formats;
    switch (language) {
    case Language::Json:
        addJsonFormats(formats, text);
        *state = outsideComment;
        break;
    case Language::Xml:
        *state = addXmlFormats(formats, text, *state);
        break;
    case Language::Text:
        *state = outsideComment;
        break;
    }
    return formats;
}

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

// TemplateSpan is a highlighted part of a template, see bridgeTemplateSpans.
struct TemplateSpan {
    int start = 0;
    int length = 0;
    QString kind;
};

// Completion is a completion offered by bridgeTemplateCompletions.
struct Completion {
    QString label;
    QString text;
};

// templateSpans asks Go for the highlighted spans of text. Text without an
// opening cannot hold an expression and is not passed to Go.
QList<TemplateSpan> templateSpans(const QString &text) {
    QList<TemplateSpan> spans;
    if (!text.contains(QLatin1String("{{"))) {
        return spans;
    }
    QByteArray data = text.toUtf8();
    size_t length = 0;
    char *result = bridgeTemplateSpans(data.data(), static_cast<size_t>(data.size()), &length);
    const QJsonArray entries = QJsonDocument::fromJson(QByteArray(result, static_cast<qsizetype>(length))).array();
    std::free(result);
    for (const QJsonValue &value : entries) {
        const QJsonObject entry = value.toObject();
        spans.append({entry[QStringLiteral("start")].toInt(), entry[QStringLiteral("length")].toInt(), entry[QStringLiteral("kind")].toString()});
    }
    return spans;
}

// templateHover asks Go what to show for the expression at position of text.
QString templateHover(const QString &text, int position) {
    if (!text.contains(QLatin1String("{{"))) {
        return {};
    }
    QByteArray data = text.toUtf8();
    size_t length = 0;
    char *result = bridgeTemplateHover(data.data(), static_cast<size_t>(data.size()), position, &length);
    const QString hover = QString::fromUtf8(result, static_cast<qsizetype>(length));
    std::free(result);
    return hover;
}

// templateCompletions asks Go for the completions at position of text and
// stores where the replaced text starts in start.
QList<Completion> templateCompletions(const QString &text, int position, int *start) {
    QByteArray data = text.toUtf8();
    size_t length = 0;
    char *result = bridgeTemplateCompletions(data.data(), static_cast<size_t>(data.size()), position, &length);
    const QJsonObject answer = QJsonDocument::fromJson(QByteArray(result, static_cast<qsizetype>(length))).object();
    std::free(result);
    *start = answer[QStringLiteral("start")].toInt();
    QList<Completion> items;
    for (const QJsonValue &value : answer[QStringLiteral("items")].toArray()) {
        const QJsonObject item = value.toObject();
        items.append({item[QStringLiteral("label")].toString(), item[QStringLiteral("text")].toString()});
    }
    return items;
}

QColor errorColor() {
    return darkPalette() ? QColor(0xff, 0x6b, 0x6b) : QColor(0xc0, 0x1c, 0x28);
}

// markField shows the text of widget in the error color while marked
// (ENV-016, HTTP-025). Only the text color is set, so all other colors keep
// following the appearance.
void markField(QWidget *widget, bool marked) {
    QPalette palette;
    if (marked) {
        palette.setColor(QPalette::Text, errorColor());
    }
    widget->setPalette(palette);
}

// fieldMarked reports whether markField marked widget.
bool fieldMarked(const QWidget *widget) {
    return widget->palette().color(QPalette::Text) == errorColor();
}

// FocusOutFilter calls entered when its widget gains the focus and left when
// the user leaves it. Opening a completion popup or switching to another
// window does not leave it.
// ElidedLabel shows a text in at most maxLines lines of its width, shortened
// with "…" at the end if it is longer. Its width never depends on the text,
// so the columns of the main window keep their widths (PLAT-016). While
// clickable, a click shows the complete text in a popup from which it can be
// selected and copied (RSP-029, RSP-030).
class ElidedLabel : public QWidget {
public:
    explicit ElidedLabel(int maxLines, QWidget *parent = nullptr) : QWidget(parent), maxLines(maxLines) {
        setSizePolicy(QSizePolicy::Ignored, QSizePolicy::Fixed);
    }

    QString text() const {
        return fullText;
    }

    // setText shows text; clickable makes a click open the popup.
    void setText(const QString &text, bool clickable = false) {
        fullText = text;
        this->clickable = clickable && !text.isEmpty();
        setCursor(this->clickable ? Qt::PointingHandCursor : Qt::ArrowCursor);
        setToolTip(this->clickable ? QCoreApplication::translate("ResponseView", "Click to see the complete message") : QString());
        updateGeometry();
        update();
    }

    void clear() {
        setText(QString());
    }

    QSize sizeHint() const override {
        return QSize(0, lineCount() * fontMetrics().lineSpacing());
    }

    QSize minimumSizeHint() const override {
        return sizeHint();
    }

    // shownLines returns the lines as painted in the current width.
    QStringList shownLines() const {
        return layoutLines(contentsRect().width());
    }

    // messagePopup returns the popup opened by a click, if any.
    QDialog *messagePopup() const {
        return popup;
    }

    // clickText opens the popup with the complete text, as a click does. It
    // returns the popup, or nullptr if the label is not clickable.
    QDialog *clickText() {
        if (!clickable) {
            return nullptr;
        }
        if (popup == nullptr) {
            popup = new QDialog(window());
            popup->setWindowTitle(QCoreApplication::translate("ResponseView", "Message"));
            auto *layout = new QVBoxLayout(popup);
            popupText = new QPlainTextEdit();
            popupText->setReadOnly(true);
            layout->addWidget(popupText);
            auto *buttons = new QDialogButtonBox(QDialogButtonBox::Close);
            QObject::connect(buttons, &QDialogButtonBox::rejected, popup, &QDialog::close);
            layout->addWidget(buttons);
            popup->resize(600, 300);
        }
        popupText->setPlainText(fullText);
        popup->show();
        popup->raise();
        return popup;
    }

protected:
    void paintEvent(QPaintEvent *) override {
        QPainter painter(this);
        painter.setPen(palette().color(QPalette::WindowText));
        const QRect area = contentsRect();
        int top = area.top();
        for (const QString &line : shownLines()) {
            painter.drawText(QRect(area.left(), top, area.width(), fontMetrics().lineSpacing()), Qt::AlignLeft | Qt::AlignVCenter, line);
            top += fontMetrics().lineSpacing();
        }
    }

    void mouseReleaseEvent(QMouseEvent *event) override {
        if (event->button() == Qt::LeftButton) {
            clickText();
        }
        QWidget::mouseReleaseEvent(event);
    }

    void resizeEvent(QResizeEvent *event) override {
        QWidget::resizeEvent(event);
        updateGeometry();
    }

private:
    // lineCount returns the number of lines the text takes, at most maxLines
    // and at least one.
    int lineCount() const {
        return qBound(1, static_cast<int>(layoutLines(contentsRect().width()).size()), maxLines);
    }

    // layoutLines breaks the text into at most maxLines lines of width and
    // shortens the last one with "…" if text remains.
    QStringList layoutLines(int width) const {
        QStringList lines;
        QString text = fullText;
        text.replace(QLatin1Char('\n'), QLatin1Char(' '));
        if (text.isEmpty() || width <= 0) {
            return lines;
        }
        QTextLayout layout(text, font());
        QTextOption option;
        option.setWrapMode(QTextOption::WrapAtWordBoundaryOrAnywhere);
        layout.setTextOption(option);
        layout.beginLayout();
        for (;;) {
            QTextLine line = layout.createLine();
            if (!line.isValid()) {
                break;
            }
            line.setLineWidth(width);
            if (static_cast<int>(lines.size()) == maxLines - 1) {
                lines.append(fontMetrics().elidedText(text.mid(line.textStart()), Qt::ElideRight, width));
                break;
            }
            lines.append(text.mid(line.textStart(), line.textLength()).trimmed());
        }
        layout.endLayout();
        return lines;
    }

    int maxLines;
    QString fullText;
    bool clickable = false;
    QDialog *popup = nullptr;
    QPlainTextEdit *popupText = nullptr;
};

class FocusOutFilter : public QObject {
public:
    FocusOutFilter(QWidget *watched, std::function<void()> entered, std::function<void()> left)
        : QObject(watched), entered(std::move(entered)), left(std::move(left)) {
        watched->installEventFilter(this);
    }

    bool eventFilter(QObject *watched, QEvent *event) override {
        if (event->type() == QEvent::FocusIn) {
            entered();
        } else if (event->type() == QEvent::FocusOut) {
            const Qt::FocusReason reason = static_cast<QFocusEvent *>(event)->reason();
            if (reason != Qt::PopupFocusReason && reason != Qt::ActiveWindowFocusReason) {
                left();
            }
        }
        return QObject::eventFilter(watched, event);
    }

private:
    std::function<void()> entered;
    std::function<void()> left;
};

// spanFormat returns the format of a highlighted span: expressions in the key
// color, undefined references and syntax errors underlined (TPL-008,
// TPL-009, TPL-014).
QTextCharFormat spanFormat(const TemplateSpan &span) {
    QTextCharFormat format;
    format.setForeground(span.kind == QLatin1String("error") ? errorColor() : highlightColors().key);
    if (span.kind != QLatin1String("expression")) {
        format.setUnderlineStyle(QTextCharFormat::WaveUnderline);
        format.setUnderlineColor(errorColor());
    }
    return format;
}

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
        highlighter->setLanguage(language);
    }

    Language language() const {
        return highlighter->language();
    }

    // rehighlightAll highlights all template editors again, after the
    // references they may contain have changed.
    static void rehighlightAll() {
        for (TemplateEdit *edit : editors()) {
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

// Column wraps a column of the main window. The splitter weights the
// preferred width of each column with its stretch factor. All columns
// therefore prefer the same width, so that the width is distributed in the
// ratio of the stretch factors instead of the contents' preferred widths.
class Column : public QWidget {
public:
    explicit Column(QWidget *content) {
        auto *layout = new QVBoxLayout(this);
        layout->setContentsMargins(0, 0, 0, 0);
        layout->addWidget(content);
    }

    QSize sizeHint() const override {
        return {1, QWidget::sizeHint().height()};
    }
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
// highlightLimit is set in the preferences (RSP-003).
qint64 highlightLimit = 2 * 1024 * 1024;

class ResponseView;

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

FoldMargin::FoldMargin(ResponseView *view) : QWidget(view), view(view) {}

QSize FoldMargin::sizeHint() const {
    return {view->marginWidth(), 0};
}

void FoldMargin::paintEvent(QPaintEvent *event) {
    view->paintMargin(event);
}

void FoldMargin::mousePressEvent(QMouseEvent *event) {
    if (event->button() == Qt::LeftButton || event->button() == Qt::RightButton) {
        view->clickFold(view->lineAt(static_cast<int>(event->position().y())), event->button() == Qt::RightButton);
    }
}

struct Actions {
    QAction *newWorkspace = nullptr;
    QAction *openWorkspace = nullptr;
    QAction *save = nullptr;
    QAction *closeWorkspace = nullptr;
    QMenu *import = nullptr;
    QAction *importBruno = nullptr;
    QAction *quit = nullptr;
    QAction *newAPI = nullptr;
    QAction *newChain = nullptr;
    QAction *runChain = nullptr;
    QAction *newRequest = nullptr;
    QAction *rename = nullptr;
    QAction *duplicate = nullptr;
    QAction *remove = nullptr;
    QAction *newVariable = nullptr;
    QAction *newEnvironment = nullptr;
    QAction *send = nullptr;
    QAction *cancel = nullptr;
    QAction *saveBody = nullptr;
};

class AuthEditor;

class SendingOverlay;

struct Views {
    QSplitter *columns = nullptr;
    QTreeView *workspaceTree = nullptr;
    QStandardItemModel *workspaceModel = nullptr;
    bool workspaceOpen = false;
    bool workspaceReadOnly = false;
    bool workspaceModified = false;
    QString workspaceTitle;
    // The environment selector shows the environments of environmentAPI.
    QComboBox *environmentSelector = nullptr;
    QHBoxLayout *environmentRow = nullptr;
    QString environmentAPI;
    ElidedLabel *editorTitle = nullptr;
    QStackedWidget *editors = nullptr;
    QWidget *editor = nullptr;
    // loadingRequest, loadingAPI and loadingChain suppress change
    // notifications while the bridge fills the editors.
    bool loadingRequest = false;
    bool loadingAPI = false;
    bool loadingChain = false;
    bool requestLoaded = false;
    bool sending = false;
    QComboBox *method = nullptr;
    // composedURL shows the URL the request is sent to; url edits the path.
    QLineEdit *composedURL = nullptr;
    TemplateEdit *url = nullptr;
    QPushButton *send = nullptr;
    QPushButton *cancel = nullptr;
    // sendingOverlay lies over the response column while sending (MET-013).
    SendingOverlay *sendingOverlay = nullptr;
    QTableWidget *query = nullptr;
    QTableWidget *headers = nullptr;
    QTableWidget *requestInherited = nullptr;
    AuthEditor *requestAuth = nullptr;
    AuthEditor *apiAuth = nullptr;
    QComboBox *bodyType = nullptr;
    QStackedWidget *bodyPages = nullptr;
    TemplateEdit *requestBody = nullptr;
    QTableWidget *formFields = nullptr;
    QTableWidget *parts = nullptr;
    QLineEdit *binaryPath = nullptr;
    // The API editor shows apiID; apiEnvironments holds the environments as
    // last shown or edited.
    QString apiID;
    QString apiEnvironmentID;
    QJsonArray apiEnvironments;
    QListWidget *environmentList = nullptr;
    QPushButton *renameEnvironment = nullptr;
    QPushButton *deleteEnvironment = nullptr;
    QCheckBox *environmentProtected = nullptr;
    TemplateEdit *environmentBaseURL = nullptr;
    // environmentBaseURLProblem states why the base URL is invalid
    // (ENV-016, ENV-017).
    QLabel *environmentBaseURLProblem = nullptr;
    // baseURLEnvironment is the environment whose base URL field has the
    // focus, so that leaving it completes the base URL of that environment
    // even if another environment is selected meanwhile (ENV-015).
    QString baseURLEnvironment;
    QTableWidget *environmentValues = nullptr;
    QTableWidget *environmentHeaders = nullptr;
    // apiSecrets holds the declared secrets, secretStates whether they have
    // values per environment, revealedSecret the secret shown unmasked.
    QJsonArray apiSecrets;
    // The settings of the API (HTTP-010, HTTP-011, HTTP-015, HTTP-017).
    QSpinBox *apiTimeout = nullptr;
    QCheckBox *apiFollowRedirects = nullptr;
    QSpinBox *apiMaxRedirects = nullptr;
    QCheckBox *apiCookies = nullptr;
    QLineEdit *apiProxy = nullptr;
    QPushButton *clearCookies = nullptr;
    // The TLS settings of the environment (HTTP-012 to HTTP-014).
    QCheckBox *tlsVerify = nullptr;
    QPlainTextEdit *tlsCAFiles = nullptr;
    QLineEdit *tlsCertFile = nullptr;
    QLineEdit *tlsKeyFile = nullptr;
    QComboBox *tlsKeySecret = nullptr;
    QLabel *tlsInherited = nullptr;
    // insecureIndicator shows that TLS verification is disabled in the
    // active environment (HTTP-013).
    QLabel *insecureIndicator = nullptr;
    QJsonObject secretStates;
    bool secretsAvailable = false;
    QString revealedSecret;
    QTableWidget *environmentSecrets = nullptr;
    QPushButton *revealSecret = nullptr;
    QPushButton *clearSecret = nullptr;
    QLabel *secretStatus = nullptr;
    QListWidget *secretList = nullptr;
    QListWidget *variableList = nullptr;
    QTableWidget *apiHeaders = nullptr;
    QString chainID;
    // chainSteps shows the requests of the chain as cards with the actions
    // between them (CHN-001, CHN-003); chainRequests and chainActions hold
    // them as received from Go.
    QListWidget *chainSteps = nullptr;
    QJsonArray chainRequests;
    QJsonArray chainActions;
    QPushButton *runChainButton = nullptr;
    // runPanel lists the requests of the last run of the selected chain
    // above the response view (CHN-009); runChain is that chain.
    QWidget *runPanel = nullptr;
    QTreeWidget *runList = nullptr;
    QLabel *runReason = nullptr;
    QPushButton *restartRun = nullptr;
    QString runChain;
    bool loadingRun = false;
    QPushButton *addAction = nullptr;
    QPushButton *editAction = nullptr;
    QPushButton *deleteAction = nullptr;
    // actionDialog edits one action; actionProblem states why it cannot be
    // saved (CHN-004).
    QPointer<QDialog> actionDialog;
    QLabel *actionProblem = nullptr;
    // warnBeforeExecute marks the request as requiring confirmation before
    // every sending (HTTP-026).
    QCheckBox *warnBeforeExecute = nullptr;
    // requestTabs holds query, headers, body and authentication of the
    // request; requestReadOnly is set while a request below a chain is shown
    // (CHN-015).
    QTabWidget *requestTabs = nullptr;
    bool requestReadOnly = false;
    // status shows the status or the error message of the response in at
    // most two lines (RSP-029).
    ElidedLabel *status = nullptr;
    QLabel *duration = nullptr;
    // received shows when the response was received (MET-012).
    QLabel *received = nullptr;
    QLabel *size = nullptr;
    QLabel *notice = nullptr;
    // viewAll shows the complete body; it is shown only for a body longer
    // than the displayed beginning (RSP-023 to RSP-025).
    QCheckBox *viewAll = nullptr;
    // saveBody saves the received body (RSP-014); binaryBody describes a
    // body that is not text instead of the response view (RSP-009).
    QPushButton *saveBody = nullptr;
    QLabel *binaryBody = nullptr;
    bool hasBody = false;
    ResponseView *responseView = nullptr;
    // responsePath shows the JSONPath at the cursor where paths is set
    // (RSP-027); pathTimer delays asking Go while the cursor moves.
    QLineEdit *responsePath = nullptr;
    QTimer *pathTimer = nullptr;
    bool paths = false;
    // The search bar (SRCH-001 to SRCH-011). searchSerial counts the
    // searches, searchCount is the number of matches or -1 while searching,
    // searchTotal the number of JSONPath results in the complete body if it
    // differs, searchCurrent the selected match.
    QComboBox *searchMode = nullptr;
    QLineEdit *searchField = nullptr;
    QCheckBox *matchCase = nullptr;
    QLabel *searchStatus = nullptr;
    QToolButton *previousMatch = nullptr;
    QToolButton *nextMatch = nullptr;
    QTimer *searchTimer = nullptr;
    int searchSerial = 0;
    int searchCount = 0;
    int searchTotal = 0;
    int searchCurrent = -1;
    QTableWidget *responseHeaders = nullptr;
    QTableWidget *metrics = nullptr;
    QPlainTextEdit *effectiveRequest = nullptr;
};

constexpr int requestPage = 0;
constexpr int apiPage = 1;
constexpr int chainPage = 2;

constexpr int idRole = Qt::UserRole;
constexpr int kindRole = Qt::UserRole + 1;

// Both objects live until the process exits.
QApplication *application = nullptr;
QMainWindow *mainWindow = nullptr;
// splash is the splash screen while it is shown, splashShown measures how
// long (PLAT-011).
QPointer<QWidget> splash;
QElapsedTimer splashShown;
// aboutVersion and aboutImage are shown in the About dialog (PLAT-014).
QString aboutVersion;
QByteArray aboutImage;
// splashSize and aboutSize are the logical sizes the images are shown at,
// whatever their pixel size.
constexpr qreal splashSize = 512;
constexpr qreal aboutSize = 128;
Views views;
Actions actions;

// appearanceMode is "dark", "light" or "system" (PLAT-009).
QString appearanceMode = QStringLiteral("dark");

// applyAppearance applies appearanceMode without restart and highlights all
// text again in colors fitting the new background.
void applyAppearance() {
    bool dark = appearanceMode != QLatin1String("light");
#if QT_VERSION >= QT_VERSION_CHECK(6, 8, 0)
    if (appearanceMode == QLatin1String("system")) {
        QGuiApplication::styleHints()->unsetColorScheme();
        dark = QGuiApplication::styleHints()->colorScheme() == Qt::ColorScheme::Dark;
    } else {
        QGuiApplication::styleHints()->setColorScheme(dark ? Qt::ColorScheme::Dark : Qt::ColorScheme::Light);
    }
#endif
    if (dark) {
        applyDarkAppearance();
    } else {
        QApplication::setPalette(QApplication::style()->standardPalette());
    }
    if (views.responseView != nullptr) {
        views.responseView->rehighlight();
    }
    TemplateEdit::rehighlightAll();
    if (mainWindow != nullptr) {
        for (QAbstractItemView *view : mainWindow->findChildren<QAbstractItemView *>()) {
            view->viewport()->update();
        }
    }
}

void sendCommand(const QJsonObject &command) {
    QByteArray data = QJsonDocument(command).toJson(QJsonDocument::Compact);
    bridgeCommand(data.data(), static_cast<size_t>(data.size()));
}

QString selectedID() {
    const QModelIndex current = views.workspaceTree->currentIndex();
    return current.isValid() ? current.data(idRole).toString() : QString();
}

QString selectedKind() {
    const QModelIndex current = views.workspaceTree->currentIndex();
    return current.isValid() ? current.data(kindRole).toString() : QString();
}

QString selectedName() {
    const QModelIndex current = views.workspaceTree->currentIndex();
    return current.isValid() ? current.data(Qt::UserRole + 2).toString() : QString();
}

// updateActions enables the commands that apply to the current state.
void updateActions() {
    const bool writable = views.workspaceOpen && !views.workspaceReadOnly;
    const bool selected = !selectedID().isEmpty();
    const bool hasAPI = views.workspaceModel->rowCount() > 0;
    actions.save->setEnabled(writable);
    actions.closeWorkspace->setEnabled(views.workspaceOpen);
    // Insomnia and OpenAPI are also imported into a new workspace while none
    // is open (XCH-026); Bruno only into an open one.
    actions.import->setEnabled(writable || !views.workspaceOpen);
    actions.importBruno->setEnabled(writable);
    actions.newAPI->setEnabled(writable);
    actions.newChain->setEnabled(writable && hasAPI);
    actions.newRequest->setEnabled(writable && hasAPI);
    // A request below a chain is changed only in its API (CHN-015).
    const bool reference = selectedKind() == QLatin1String("reference");
    actions.rename->setEnabled(writable && selected && !reference);
    actions.duplicate->setEnabled(writable && selected && !reference);
    actions.remove->setEnabled(writable && selected);
    actions.newVariable->setEnabled(writable && !views.environmentAPI.isEmpty());
    actions.newEnvironment->setEnabled(writable && !views.environmentAPI.isEmpty());
    actions.send->setEnabled(views.requestLoaded && !views.sending);
    actions.runChain->setEnabled(selectedKind() == QLatin1String("chain") && !views.sending);
    views.runChainButton->setEnabled(!views.sending);
    views.restartRun->setEnabled(!views.sending);
    actions.cancel->setEnabled(views.sending);
    actions.saveBody->setEnabled(views.hasBody);
}

// confirmDiscard asks how to handle unsaved changes before the workspace is
// closed (WS-010). It returns false if the user cancels.
bool confirmDiscard() {
    if (!views.workspaceOpen || !views.workspaceModified) {
        return true;
    }
    const auto answer = QMessageBox::question(
        mainWindow, QCoreApplication::translate("MainWindow", "Unsaved changes"),
        QCoreApplication::translate("MainWindow", "The workspace has unsaved changes. Save them?"),
        QMessageBox::Save | QMessageBox::Discard | QMessageBox::Cancel, QMessageBox::Save);
    if (answer == QMessageBox::Cancel) {
        return false;
    }
    if (answer == QMessageBox::Save) {
        sendCommand({{"command", "save"}});
    }
    return true;
}

QString askName(const QString &title, const QString &label, const QString &initial) {
    bool accepted = false;
    const QString name = QInputDialog::getText(mainWindow, title, label, QLineEdit::Normal, initial, &accepted).trimmed();
    return accepted ? name : QString();
}

void createElement(const char *command, const QString &title, const QString &defaultName) {
    const QString name = askName(title, QCoreApplication::translate("Workspace", "Name:"), defaultName);
    if (!name.isEmpty()) {
        sendCommand({{"command", command}, {"name", name}, {"id", selectedID()}});
    }
}

// SplashOverlay is the splash screen. It lies centered over the main window
// instead of being a window of its own, because Wayland lets an application
// neither position its windows nor keep them on top (PLAT-011). It is shown
// at 512 × 512 logical pixels, smaller if the main window is smaller, and a
// click closes it (PLAT-012).
class SplashOverlay : public QWidget {
public:
    SplashOverlay(const QByteArray &image, QWidget *parent) : QWidget(parent) {
        pixmap.loadFromData(image);
        setAttribute(Qt::WA_DeleteOnClose);
        parent->installEventFilter(this);
        place();
        raise();
    }

protected:
    bool eventFilter(QObject *watched, QEvent *event) override {
        if (event->type() == QEvent::Resize) {
            place();
        }
        return QWidget::eventFilter(watched, event);
    }

    void paintEvent(QPaintEvent *) override {
        QPainter painter(this);
        painter.setRenderHint(QPainter::SmoothPixmapTransform);
        painter.drawPixmap(rect(), pixmap);
    }

    void mousePressEvent(QMouseEvent *) override {
        close();
    }

private:
    void place() {
        const QSize area = parentWidget()->size();
        const int side = qMin(static_cast<int>(splashSize), qMin(area.width(), area.height()));
        setGeometry((area.width() - side) / 2, (area.height() - side) / 2, side, side);
    }

    QPixmap pixmap;
};

// MainWindow asks about unsaved changes and reports its state when closed.
class MainWindow : public QMainWindow {
protected:
    void closeEvent(QCloseEvent *event) override {
        if (!confirmDiscard()) {
            event->ignore();
            return;
        }
        QByteArray geometry = saveGeometry();
        QByteArray splitter = views.columns->saveState();
        bridgeWindowClosing(geometry.data(), static_cast<size_t>(geometry.size()),
                            splitter.data(), static_cast<size_t>(splitter.size()));
        event->accept();
    }
};

// WorkspaceTreeView passes drops to Go instead of moving rows itself, so that
// Go checks and performs every move.
class WorkspaceTreeView : public QTreeView {
protected:
    void dropEvent(QDropEvent *event) override {
        const QString id = selectedID();
        if (id.isEmpty() || event->source() != this) {
            event->ignore();
            return;
        }
        const QModelIndex target = indexAt(event->position().toPoint());
        QModelIndex parent;
        int position = 0;
        switch (dropIndicatorPosition()) {
        case QAbstractItemView::OnItem:
            parent = target;
            position = model()->rowCount(target);
            break;
        case QAbstractItemView::AboveItem:
            parent = target.parent();
            position = target.row();
            break;
        case QAbstractItemView::BelowItem:
            parent = target.parent();
            position = target.row() + 1;
            break;
        case QAbstractItemView::OnViewport:
            position = model()->rowCount();
            break;
        }
        // Moving an element down within its parent counts its old position.
        if (const QModelIndex source = currentIndex(); source.parent() == parent && source.row() < position) {
            --position;
        }
        event->setDropAction(Qt::IgnoreAction);
        event->accept();
        sendCommand({{"command", "move"}, {"id", id}, {"parent", parent.isValid() ? parent.data(idRole).toString() : QString()}, {"position", position}});
    }
};

QTableWidget *createRowTable() {
    auto *table = new QTableWidget(0, 3);
    table->setHorizontalHeaderLabels({
        QCoreApplication::translate("RequestEditor", "On"),
        QCoreApplication::translate("RequestEditor", "Name"),
        QCoreApplication::translate("RequestEditor", "Value"),
    });
    table->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    table->horizontalHeader()->setStretchLastSection(true);
    table->verticalHeader()->hide();
    table->setItemDelegateForColumn(2, new TemplateDelegate(table));
    return table;
}

QTableWidgetItem *checkItem(bool checked) {
    auto *item = new QTableWidgetItem();
    item->setFlags(Qt::ItemIsUserCheckable | Qt::ItemIsEnabled | Qt::ItemIsSelectable);
    item->setCheckState(checked ? Qt::Checked : Qt::Unchecked);
    return item;
}

QTableWidgetItem *readOnlyItem(const QString &text) {
    auto *item = new QTableWidgetItem(text);
    item->setFlags(Qt::ItemIsEnabled | Qt::ItemIsSelectable);
    return item;
}

void addRow(QTableWidget *table, const QString &name, const QString &value, bool enabled) {
    const int row = table->rowCount();
    table->insertRow(row);
    table->setItem(row, 0, checkItem(enabled));
    table->setItem(row, 1, new QTableWidgetItem(name));
    table->setItem(row, 2, new QTableWidgetItem(value));
}

QWidget *createRowEditor(QTableWidget *table) {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    layout->addWidget(table);
    auto *buttons = new QHBoxLayout();
    auto *add = new QPushButton(QCoreApplication::translate("RequestEditor", "Add"));
    auto *remove = new QPushButton(QCoreApplication::translate("RequestEditor", "Remove"));
    buttons->addWidget(add);
    buttons->addWidget(remove);
    buttons->addStretch();
    layout->addLayout(buttons);
    QObject::connect(add, &QPushButton::clicked, table, [table]() {
        addRow(table, QString(), QString(), true);
        table->setCurrentCell(table->rowCount() - 1, 1);
        table->editItem(table->item(table->rowCount() - 1, 1));
    });
    QObject::connect(remove, &QPushButton::clicked, table, [table]() {
        if (const int row = table->currentRow(); row >= 0) {
            table->removeRow(row);
        }
    });
    return container;
}

QJsonArray rowsToJson(QTableWidget *table) {
    QJsonArray rows;
    for (int row = 0; row < table->rowCount(); ++row) {
        if (table->item(row, 0) == nullptr || table->item(row, 1) == nullptr || table->item(row, 2) == nullptr) {
            continue;
        }
        QJsonObject entry;
        entry[QStringLiteral("enabled")] = table->item(row, 0)->checkState() == Qt::Checked;
        entry[QStringLiteral("name")] = table->item(row, 1)->text();
        entry[QStringLiteral("value")] = table->item(row, 2)->text();
        rows.append(entry);
    }
    return rows;
}

void setEditorRows(QTableWidget *table, const QJsonArray &rows) {
    table->setRowCount(0);
    for (const QJsonValue &value : rows) {
        const QJsonObject row = value.toObject();
        addRow(table, row[QStringLiteral("name")].toString(), row[QStringLiteral("value")].toString(),
               row[QStringLiteral("enabled")].toBool());
    }
}

// createInheritedTable creates the table of inherited headers. Unchecking a
// header suppresses it (HTTP-023).
QTableWidget *createInheritedTable() {
    auto *table = new QTableWidget(0, 4);
    table->setHorizontalHeaderLabels({
        QCoreApplication::translate("RequestEditor", "Send"),
        QCoreApplication::translate("RequestEditor", "Name"),
        QCoreApplication::translate("RequestEditor", "Value"),
        QCoreApplication::translate("RequestEditor", "From"),
    });
    table->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    table->horizontalHeader()->setSectionResizeMode(2, QHeaderView::Stretch);
    table->verticalHeader()->hide();
    table->setItemDelegateForColumn(2, new TemplateDelegate(table));
    return table;
}

void setInheritedRows(QTableWidget *table, const QJsonArray &rows) {
    table->setRowCount(0);
    for (const QJsonValue &value : rows) {
        const QJsonObject entry = value.toObject();
        const int row = table->rowCount();
        const QString from = entry[QStringLiteral("from")].toString();
        table->insertRow(row);
        table->setItem(row, 0, checkItem(entry[QStringLiteral("sent")].toBool()));
        table->setItem(row, 1, readOnlyItem(entry[QStringLiteral("name")].toString()));
        table->setItem(row, 2, readOnlyItem(entry[QStringLiteral("value")].toString()));
        table->setItem(row, 3, readOnlyItem(from.isEmpty() ? QCoreApplication::translate("RequestEditor", "not inherited") : from));
    }
}

QJsonArray suppressedNames(QTableWidget *table) {
    QJsonArray names;
    for (int row = 0; row < table->rowCount(); ++row) {
        if (table->item(row, 0) != nullptr && table->item(row, 1) != nullptr && table->item(row, 0)->checkState() != Qt::Checked) {
            names.append(table->item(row, 1)->text());
        }
    }
    return names;
}

QWidget *createHeaderEditor(QTableWidget *own, QTableWidget *inherited) {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    layout->setContentsMargins(0, 0, 0, 0);
    layout->addWidget(createRowEditor(own), 3);
    auto *label = new QLabel(QCoreApplication::translate("RequestEditor", "Inherited headers (uncheck to suppress):"));
    label->setWordWrap(true);
    layout->addWidget(label);
    layout->addWidget(inherited, 2);
    return container;
}

void addPartRow(const QString &name, const QString &kind, const QString &value, const QString &contentType, bool enabled) {
    QTableWidget *table = views.parts;
    const int row = table->rowCount();
    table->insertRow(row);
    table->setItem(row, 0, checkItem(enabled));
    table->setItem(row, 1, new QTableWidgetItem(name));
    auto *kindItem = readOnlyItem(kind == QLatin1String("file") ? QCoreApplication::translate("RequestEditor", "File")
                                                                 : QCoreApplication::translate("RequestEditor", "Text"));
    kindItem->setData(Qt::UserRole, kind);
    table->setItem(row, 2, kindItem);
    table->setItem(row, 3, new QTableWidgetItem(value));
    table->setItem(row, 4, new QTableWidgetItem(contentType));
}

QJsonArray partsToJson() {
    QJsonArray parts;
    for (int row = 0; row < views.parts->rowCount(); ++row) {
        bool complete = true;
        for (int column = 0; column < views.parts->columnCount(); ++column) {
            complete = complete && views.parts->item(row, column) != nullptr;
        }
        if (!complete) {
            continue;
        }
        QJsonObject part;
        part[QStringLiteral("enabled")] = views.parts->item(row, 0)->checkState() == Qt::Checked;
        part[QStringLiteral("name")] = views.parts->item(row, 1)->text();
        part[QStringLiteral("kind")] = views.parts->item(row, 2)->data(Qt::UserRole).toString();
        part[QStringLiteral("value")] = views.parts->item(row, 3)->text();
        part[QStringLiteral("content_type")] = views.parts->item(row, 4)->text();
        parts.append(part);
    }
    return parts;
}

// chooseFile lets the user choose a file for the body or a part. Go stores
// its path relative to the workspace file (HTTP-005).
void chooseFile(const char *target, int position) {
    const QString path = QFileDialog::getOpenFileName(mainWindow, QCoreApplication::translate("RequestEditor", "Choose file"), QString(), QString(),
                                                      nullptr, QFileDialog::DontUseNativeDialog);
    if (!path.isEmpty()) {
        sendCommand({{"command", "choose_file"}, {"target", target}, {"position", position}, {"path", path}});
    }
}

// AuthEditor edits an authentication configuration (SPECS Appendix A.8) and
// shows which configuration applies and where it comes from (AUTH-014).
class AuthEditor : public QWidget {
public:
    // inheritable tells whether the element can inherit its
    // authentication, which an API cannot.
    explicit AuthEditor(bool inheritable) {
        auto *layout = new QVBoxLayout(this);
        auto *typeLine = new QHBoxLayout();
        typeLine->addWidget(new QLabel(QCoreApplication::translate("AuthEditor", "Type:")));
        type = new QComboBox();
        if (inheritable) {
            type->addItem(QCoreApplication::translate("AuthEditor", "Inherit"), QStringLiteral("inherit"));
        }
        type->addItem(QCoreApplication::translate("AuthEditor", "None"), QStringLiteral("none"));
        type->addItem(QCoreApplication::translate("AuthEditor", "Basic"), QStringLiteral("basic"));
        type->addItem(QCoreApplication::translate("AuthEditor", "Bearer token"), QStringLiteral("bearer"));
        type->addItem(QCoreApplication::translate("AuthEditor", "API key"), QStringLiteral("api_key"));
        type->addItem(QCoreApplication::translate("AuthEditor", "OAuth 2.0 Client Credentials"), QStringLiteral("oauth2_client_credentials"));
        type->addItem(QCoreApplication::translate("AuthEditor", "Chain"), QStringLiteral("chain"));
        typeLine->addWidget(type, 1);
        layout->addLayout(typeLine);
        applied = new QLabel();
        applied->setWordWrap(true);
        QFont font = applied->font();
        font.setItalic(true);
        applied->setFont(font);
        layout->addWidget(applied);

        pages = new QStackedWidget();
        pages->addWidget(new QWidget());
        auto *basic = new QWidget();
        auto *basicForm = new QFormLayout(basic);
        basicForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        username = addField(basicForm, QCoreApplication::translate("AuthEditor", "Username:"));
        password = addField(basicForm, QCoreApplication::translate("AuthEditor", "Password:"));
        pages->addWidget(basic);
        auto *bearer = new QWidget();
        auto *bearerForm = new QFormLayout(bearer);
        bearerForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        token = addField(bearerForm, QCoreApplication::translate("AuthEditor", "Token:"));
        pages->addWidget(bearer);
        auto *apiKey = new QWidget();
        auto *apiKeyForm = new QFormLayout(apiKey);
        apiKeyForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        keyName = addField(apiKeyForm, QCoreApplication::translate("AuthEditor", "Name:"));
        keyValue = addField(apiKeyForm, QCoreApplication::translate("AuthEditor", "Value:"));
        keyIn = new QComboBox();
        keyIn->addItem(QCoreApplication::translate("AuthEditor", "Header"), QStringLiteral("header"));
        keyIn->addItem(QCoreApplication::translate("AuthEditor", "Query parameter"), QStringLiteral("query"));
        apiKeyForm->addRow(QCoreApplication::translate("AuthEditor", "Send as:"), keyIn);
        pages->addWidget(apiKey);
        auto *oauth = new QWidget();
        auto *oauthLayout = new QVBoxLayout(oauth);
        oauthLayout->setContentsMargins(0, 0, 0, 0);
        auto *oauthForm = new QFormLayout();
        oauthForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        tokenURL = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Token URL:"));
        clientID = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Client ID:"));
        clientSecret = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Client secret:"));
        scope = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Scope:"));
        clientAuth = new QComboBox();
        clientAuth->addItem(QCoreApplication::translate("AuthEditor", "HTTP Basic"), QStringLiteral("basic"));
        clientAuth->addItem(QCoreApplication::translate("AuthEditor", "Request body"), QStringLiteral("post"));
        clientAuth->setToolTip(QCoreApplication::translate("AuthEditor", "client_secret_basic or client_secret_post"));
        oauthForm->addRow(QCoreApplication::translate("AuthEditor", "Client authentication:"), clientAuth);
        margin = new QSpinBox();
        margin->setRange(0, 24 * 60 * 60);
        margin->setSuffix(QCoreApplication::translate("AuthEditor", " s"));
        oauthForm->addRow(QCoreApplication::translate("AuthEditor", "Renew before expiry:"), margin);
        retry = new QCheckBox(QCoreApplication::translate("AuthEditor", "Retry once after 401"));
        retry->setToolTip(QCoreApplication::translate("AuthEditor", "After status 401, obtain a new token and repeat the request once."));
        oauthForm->addRow(retry);
        oauthLayout->addLayout(oauthForm);
        oauthLayout->addWidget(new QLabel(QCoreApplication::translate("AuthEditor", "Additional parameters:")));
        extraParams = createRowTable();
        oauthLayout->addWidget(createRowEditor(extraParams));
        auto *discard = new QPushButton(QCoreApplication::translate("AuthEditor", "Discard cached token"));
        auto *discardLine = new QHBoxLayout();
        discardLine->addWidget(discard);
        discardLine->addStretch();
        oauthLayout->addLayout(discardLine);
        pages->addWidget(oauth);
        // The value of a chain authentication comes from the response of the
        // last request of a chain of the API (AUTH-015).
        auto *chainPage = new QWidget();
        auto *chainForm = new QFormLayout(chainPage);
        chainForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        chain = new QComboBox();
        chainForm->addRow(QCoreApplication::translate("AuthEditor", "Chain:"), chain);
        chainSource = new QLineEdit();
        chainSource->setPlaceholderText(QStringLiteral("$.access_token"));
        chainSource->setToolTip(QCoreApplication::translate("AuthEditor", "JSONPath of the value in the response of the last request of the chain"));
        chainForm->addRow(QCoreApplication::translate("AuthEditor", "Value:"), chainSource);
        chainApply = new QComboBox();
        chainApply->addItem(QCoreApplication::translate("AuthEditor", "Bearer token"), QStringLiteral("bearer"));
        chainApply->addItem(QCoreApplication::translate("AuthEditor", "Header"), QStringLiteral("header"));
        chainApply->addItem(QCoreApplication::translate("AuthEditor", "Query parameter"), QStringLiteral("query"));
        chainForm->addRow(QCoreApplication::translate("AuthEditor", "Send as:"), chainApply);
        chainName = addField(chainForm, QCoreApplication::translate("AuthEditor", "Name:"));
        pages->addWidget(chainPage);
        layout->addWidget(pages, 1);

        QObject::connect(type, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) {
            pages->setCurrentIndex(page());
            notify();
        });
        for (TemplateEdit *edit : {username, password, token, keyName, keyValue, tokenURL, clientID, clientSecret, scope, chainName}) {
            QObject::connect(edit, &QPlainTextEdit::textChanged, this, [this]() { notify(); });
        }
        QObject::connect(keyIn, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) { notify(); });
        QObject::connect(chain, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) { notify(); });
        QObject::connect(chainApply, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) {
            chainName->setEnabled(chainApply->currentData().toString() != QLatin1String("bearer"));
            notify();
        });
        QObject::connect(chainSource, &QLineEdit::textChanged, this, [this]() { notify(); });
        QObject::connect(clientAuth, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) { notify(); });
        QObject::connect(margin, QOverload<int>::of(&QSpinBox::valueChanged), this, [this](int) { notify(); });
        QObject::connect(retry, &QCheckBox::toggled, this, [this]() { notify(); });
        QObject::connect(extraParams->model(), &QAbstractItemModel::dataChanged, this, [this]() { notify(); });
        QObject::connect(extraParams->model(), &QAbstractItemModel::rowsRemoved, this, [this]() { notify(); });
        QObject::connect(extraParams->model(), &QAbstractItemModel::rowsInserted, this, [this]() { notify(); });
        QObject::connect(discard, &QPushButton::clicked, this, []() { sendCommand({{"command", "discard_token"}, {"id", selectedID()}}); });
    }

    void setState(const QJsonObject &auth) {
        loading = true;
        const int index = type->findData(auth[QStringLiteral("type")].toString());
        type->setCurrentIndex(index >= 0 ? index : 0);
        pages->setCurrentIndex(page());
        applied->setText(auth[QStringLiteral("applied")].toString());
        username->setText(auth[QStringLiteral("username")].toString());
        password->setText(auth[QStringLiteral("password")].toString());
        token->setText(auth[QStringLiteral("token")].toString());
        keyName->setText(auth[QStringLiteral("name")].toString());
        keyValue->setText(auth[QStringLiteral("value")].toString());
        keyIn->setCurrentIndex(qMax(0, keyIn->findData(auth[QStringLiteral("in")].toString())));
        tokenURL->setText(auth[QStringLiteral("token_url")].toString());
        clientID->setText(auth[QStringLiteral("client_id")].toString());
        clientSecret->setText(auth[QStringLiteral("client_secret")].toString());
        scope->setText(auth[QStringLiteral("scope")].toString());
        clientAuth->setCurrentIndex(qMax(0, clientAuth->findData(auth[QStringLiteral("client_auth")].toString())));
        margin->setValue(auth.contains(QStringLiteral("expiry_margin_s")) ? auth[QStringLiteral("expiry_margin_s")].toInt() : 30);
        retry->setChecked(auth[QStringLiteral("retry_on_401")].toBool());
        setEditorRows(extraParams, auth[QStringLiteral("extra_params")].toArray());
        chain->clear();
        for (const QJsonValue &value : auth[QStringLiteral("chains")].toArray()) {
            chain->addItem(value.toObject()[QStringLiteral("name")].toString(), value.toObject()[QStringLiteral("id")].toString());
        }
        chain->setCurrentIndex(qMax(0, chain->findData(auth[QStringLiteral("chain")].toString())));
        chainSource->setText(auth[QStringLiteral("source")].toString());
        chainApply->setCurrentIndex(qMax(0, chainApply->findData(auth[QStringLiteral("apply")].toString())));
        chainName->setText(auth[QStringLiteral("name")].toString());
        chainName->setEnabled(chainApply->currentData().toString() != QLatin1String("bearer"));
        loading = false;
    }

    QJsonObject state() const {
        QJsonObject auth;
        auth[QStringLiteral("type")] = type->currentData().toString();
        auth[QStringLiteral("username")] = username->text();
        auth[QStringLiteral("password")] = password->text();
        auth[QStringLiteral("token")] = token->text();
        auth[QStringLiteral("name")] = keyName->text();
        auth[QStringLiteral("value")] = keyValue->text();
        auth[QStringLiteral("in")] = keyIn->currentData().toString();
        auth[QStringLiteral("token_url")] = tokenURL->text().trimmed();
        auth[QStringLiteral("client_id")] = clientID->text();
        auth[QStringLiteral("client_secret")] = clientSecret->text();
        auth[QStringLiteral("scope")] = scope->text();
        auth[QStringLiteral("client_auth")] = clientAuth->currentData().toString();
        auth[QStringLiteral("expiry_margin_s")] = margin->value();
        auth[QStringLiteral("retry_on_401")] = retry->isChecked();
        auth[QStringLiteral("extra_params")] = rowsToJson(extraParams);
        auth[QStringLiteral("chain")] = chain->currentData().toString();
        auth[QStringLiteral("source")] = chainSource->text().trimmed();
        auth[QStringLiteral("apply")] = chainApply->currentData().toString();
        if (auth[QStringLiteral("type")].toString() == QLatin1String("chain")) {
            auth[QStringLiteral("name")] = chainName->text();
        }
        return auth;
    }

    // changed is called whenever the user changes the configuration.
    std::function<void()> changed;

private:
    static TemplateEdit *addField(QFormLayout *form, const QString &label) {
        auto *edit = new TemplateEdit(true);
        form->addRow(label, edit);
        return edit;
    }

    int page() const {
        const QString current = type->currentData().toString();
        if (current == QLatin1String("basic")) {
            return 1;
        }
        if (current == QLatin1String("bearer")) {
            return 2;
        }
        if (current == QLatin1String("api_key")) {
            return 3;
        }
        if (current == QLatin1String("oauth2_client_credentials")) {
            return 4;
        }
        if (current == QLatin1String("chain")) {
            return 5;
        }
        return 0;
    }

    void notify() {
        if (!loading && changed) {
            changed();
        }
    }

    bool loading = false;
    QComboBox *type = nullptr;
    QLabel *applied = nullptr;
    QStackedWidget *pages = nullptr;
    TemplateEdit *username = nullptr;
    TemplateEdit *password = nullptr;
    TemplateEdit *token = nullptr;
    TemplateEdit *keyName = nullptr;
    TemplateEdit *keyValue = nullptr;
    QComboBox *keyIn = nullptr;
    TemplateEdit *tokenURL = nullptr;
    TemplateEdit *clientID = nullptr;
    TemplateEdit *clientSecret = nullptr;
    TemplateEdit *scope = nullptr;
    QComboBox *clientAuth = nullptr;
    QSpinBox *margin = nullptr;
    QCheckBox *retry = nullptr;
    QTableWidget *extraParams = nullptr;
    QComboBox *chain = nullptr;
    QLineEdit *chainSource = nullptr;
    QComboBox *chainApply = nullptr;
    TemplateEdit *chainName = nullptr;
};

QByteArray editorState() {
    QJsonObject state;
    state[QStringLiteral("method")] = views.method->currentText().trimmed();
    state[QStringLiteral("url")] = views.url->text().trimmed();
    state[QStringLiteral("query")] = rowsToJson(views.query);
    state[QStringLiteral("headers")] = rowsToJson(views.headers);
    state[QStringLiteral("suppress_headers")] = suppressedNames(views.requestInherited);
    QJsonObject body;
    body[QStringLiteral("type")] = views.bodyType->currentData().toString();
    body[QStringLiteral("text")] = views.requestBody->text();
    body[QStringLiteral("fields")] = rowsToJson(views.formFields);
    body[QStringLiteral("parts")] = partsToJson();
    body[QStringLiteral("path")] = views.binaryPath->text().trimmed();
    state[QStringLiteral("body")] = body;
    state[QStringLiteral("auth")] = views.requestAuth->state();
    state[QStringLiteral("warn_before_execute")] = views.warnBeforeExecute->isChecked();
    return QJsonDocument(state).toJson(QJsonDocument::Compact);
}

void requestSend() {
    if (!views.requestLoaded || views.sending) {
        return;
    }
    QByteArray data = editorState();
    bridgeSendRequested(data.data(), static_cast<size_t>(data.size()));
}

void editorChanged() {
    if (views.loadingRequest || !views.requestLoaded) {
        return;
    }
    QByteArray data = editorState();
    bridgeEditorChanged(data.data(), static_cast<size_t>(data.size()));
}

void watchTable(QTableWidget *table, void (*changed)()) {
    QObject::connect(table->model(), &QAbstractItemModel::dataChanged, table, changed);
    QObject::connect(table->model(), &QAbstractItemModel::rowsRemoved, table, changed);
    QObject::connect(table->model(), &QAbstractItemModel::rowsInserted, table, changed);
}

// bodyPage returns the page of the body editor for a body type.
int bodyPage(const QString &type) {
    if (type == QLatin1String("json") || type == QLatin1String("xml") || type == QLatin1String("text")) {
        return 1;
    }
    if (type == QLatin1String("form_urlencoded")) {
        return 2;
    }
    if (type == QLatin1String("multipart")) {
        return 3;
    }
    if (type == QLatin1String("binary")) {
        return 4;
    }
    return 0;
}

QWidget *createPartsEditor() {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    views.parts = new QTableWidget(0, 5);
    views.parts->setHorizontalHeaderLabels({
        QCoreApplication::translate("RequestEditor", "On"),
        QCoreApplication::translate("RequestEditor", "Name"),
        QCoreApplication::translate("RequestEditor", "Kind"),
        QCoreApplication::translate("RequestEditor", "Value or file"),
        QCoreApplication::translate("RequestEditor", "Content type"),
    });
    views.parts->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    views.parts->horizontalHeader()->setSectionResizeMode(2, QHeaderView::ResizeToContents);
    views.parts->horizontalHeader()->setSectionResizeMode(3, QHeaderView::Stretch);
    views.parts->verticalHeader()->hide();
    views.parts->setItemDelegateForColumn(3, new TemplateDelegate(views.parts));
    layout->addWidget(views.parts);
    auto *addText = new QPushButton(QCoreApplication::translate("RequestEditor", "Add text part"));
    auto *addFile = new QPushButton(QCoreApplication::translate("RequestEditor", "Add file part…"));
    auto *choose = new QPushButton(QCoreApplication::translate("RequestEditor", "Choose file…"));
    auto *remove = new QPushButton(QCoreApplication::translate("RequestEditor", "Remove"));
    // Two rows of buttons keep the column narrow.
    auto *adding = new QHBoxLayout();
    adding->addWidget(addText);
    adding->addWidget(addFile);
    adding->addStretch();
    auto *changing = new QHBoxLayout();
    changing->addWidget(choose);
    changing->addWidget(remove);
    changing->addStretch();
    layout->addLayout(adding);
    layout->addLayout(changing);
    QObject::connect(addText, &QPushButton::clicked, views.parts, []() {
        addPartRow(QString(), QStringLiteral("text"), QString(), QString(), true);
        views.parts->setCurrentCell(views.parts->rowCount() - 1, 1);
        views.parts->editItem(views.parts->item(views.parts->rowCount() - 1, 1));
    });
    QObject::connect(addFile, &QPushButton::clicked, views.parts, []() {
        addPartRow(QString(), QStringLiteral("file"), QString(), QString(), true);
        views.parts->setCurrentCell(views.parts->rowCount() - 1, 1);
        chooseFile("part", views.parts->rowCount() - 1);
    });
    QObject::connect(choose, &QPushButton::clicked, views.parts, []() {
        if (const int row = views.parts->currentRow(); row >= 0) {
            chooseFile("part", row);
        }
    });
    QObject::connect(remove, &QPushButton::clicked, views.parts, []() {
        if (const int row = views.parts->currentRow(); row >= 0) {
            views.parts->removeRow(row);
        }
    });
    watchTable(views.parts, editorChanged);
    return container;
}

// updateBodyLanguage highlights the request body according to its body type
// while it does not exceed the size limit of highlighting (HTTP-031). The
// size is counted in characters, which needs no conversion while typing and
// equals the size in bytes for ASCII text.
void updateBodyLanguage() {
    const QString type = views.bodyType->currentData().toString();
    Language language = Language::Text;
    if (type == QLatin1String("json")) {
        language = Language::Json;
    } else if (type == QLatin1String("xml")) {
        language = Language::Xml;
    }
    if (views.requestBody->document()->characterCount() - 1 > highlightLimit) {
        language = Language::Text;
    }
    views.requestBody->setLanguage(language);
}

QWidget *createBodyEditor() {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    auto *typeLine = new QHBoxLayout();
    typeLine->addWidget(new QLabel(QCoreApplication::translate("RequestEditor", "Type:")));
    views.bodyType = new QComboBox();
    views.bodyType->addItem(QCoreApplication::translate("RequestEditor", "None"), QStringLiteral("none"));
    views.bodyType->addItem(QCoreApplication::translate("RequestEditor", "JSON"), QStringLiteral("json"));
    views.bodyType->addItem(QCoreApplication::translate("RequestEditor", "XML"), QStringLiteral("xml"));
    views.bodyType->addItem(QCoreApplication::translate("RequestEditor", "Text"), QStringLiteral("text"));
    views.bodyType->addItem(QCoreApplication::translate("RequestEditor", "Form URL-encoded"), QStringLiteral("form_urlencoded"));
    views.bodyType->addItem(QCoreApplication::translate("RequestEditor", "Multipart form"), QStringLiteral("multipart"));
    views.bodyType->addItem(QCoreApplication::translate("RequestEditor", "Binary file"), QStringLiteral("binary"));
    typeLine->addWidget(views.bodyType);
    typeLine->addStretch();
    layout->addLayout(typeLine);

    views.bodyPages = new QStackedWidget();
    auto *none = new QLabel(QCoreApplication::translate("RequestEditor", "This request has no body."));
    none->setAlignment(Qt::AlignLeft | Qt::AlignTop);
    views.bodyPages->addWidget(none);
    views.requestBody = new TemplateEdit(false);
    views.requestBody->setFont(QFontDatabase::systemFont(QFontDatabase::FixedFont));
    // A value of a JSON body becomes the target of an action (CHN-012).
    views.requestBody->extendMenu = [](QMenu *menu, const QPoint &position) {
        menu->addSeparator();
        QAction *target = menu->addAction(QCoreApplication::translate("RequestEditor", "Use as action target"));
        target->setEnabled(views.bodyType->currentData().toString() == QLatin1String("json"));
        const int offset = views.requestBody->cursorForPosition(position).position();
        QObject::connect(target, &QAction::triggered, menu, [offset]() {
            sendCommand({{"command", "action_target"}, {"value", views.requestBody->text()}, {"position", offset}});
        });
    };
    views.bodyPages->addWidget(views.requestBody);
    views.formFields = createRowTable();
    views.bodyPages->addWidget(createRowEditor(views.formFields));
    views.bodyPages->addWidget(createPartsEditor());
    auto *binary = new QWidget();
    auto *binaryLayout = new QVBoxLayout(binary);
    auto *pathLine = new QHBoxLayout();
    views.binaryPath = new QLineEdit();
    views.binaryPath->setPlaceholderText(QCoreApplication::translate("RequestEditor", "Path relative to the workspace file"));
    auto *choose = new QPushButton(QCoreApplication::translate("RequestEditor", "Choose file…"));
    pathLine->addWidget(views.binaryPath, 1);
    pathLine->addWidget(choose);
    binaryLayout->addLayout(pathLine);
    binaryLayout->addStretch();
    views.bodyPages->addWidget(binary);
    layout->addWidget(views.bodyPages);

    QObject::connect(views.bodyType, QOverload<int>::of(&QComboBox::currentIndexChanged), container, [](int) {
        views.bodyPages->setCurrentIndex(bodyPage(views.bodyType->currentData().toString()));
        updateBodyLanguage();
        editorChanged();
    });
    QObject::connect(views.requestBody, &QPlainTextEdit::textChanged, container, []() {
        updateBodyLanguage();
        editorChanged();
    });
    QObject::connect(views.binaryPath, &QLineEdit::textChanged, container, editorChanged);
    QObject::connect(choose, &QPushButton::clicked, container, []() { chooseFile("binary", -1); });
    watchTable(views.formFields, editorChanged);
    return container;
}

// composedURLToolTip explains the field showing the URL the request is sent
// to.
QString composedURLToolTip() {
    return QCoreApplication::translate("RequestEditor", "The URL the request is sent to: the base URL of the active environment and the path");
}

// showComposedURL shows the URL the request is sent to, marked while it is
// not an absolute http or https URL (HTTP-025).
void showComposedURL(const QString &address, bool incomplete) {
    views.composedURL->setText(address);
    views.composedURL->setCursorPosition(0);
    markField(views.composedURL, incomplete);
    views.composedURL->setToolTip(incomplete ? composedURLToolTip() + QStringLiteral("\n\n") +
                                                   QCoreApplication::translate("RequestEditor", "The URL is incomplete: the base URL of the environment is missing or invalid.")
                                             : composedURLToolTip());
}

QWidget *createRequestEditor() {
    auto *editor = new QWidget();
    auto *layout = new QVBoxLayout(editor);
    layout->setContentsMargins(0, 0, 0, 0);
    views.editor = editor;

    auto *line = new QHBoxLayout();
    views.method = new QComboBox();
    views.method->setEditable(true);
    views.method->setInsertPolicy(QComboBox::NoInsert);
    views.method->addItems({"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"});
    views.composedURL = new QLineEdit();
    views.composedURL->setReadOnly(true);
    views.composedURL->setToolTip(composedURLToolTip());
    views.composedURL->setPlaceholderText(QCoreApplication::translate("RequestEditor", "Base URL of the environment and path"));
    views.url = new TemplateEdit(true);
    views.url->setPlaceholderText(QCoreApplication::translate("RequestEditor", "/resource below the base URL, or a complete URL"));
    views.send = new QPushButton(QCoreApplication::translate("RequestEditor", "Send"));
    views.cancel = new QPushButton(QCoreApplication::translate("RequestEditor", "Cancel"));
    views.cancel->setEnabled(false);
    line->addWidget(views.method);
    line->addWidget(views.composedURL, 1);
    line->addWidget(views.send);
    line->addWidget(views.cancel);
    layout->addLayout(line);
    auto *pathLine = new QHBoxLayout();
    pathLine->addWidget(new QLabel(QCoreApplication::translate("RequestEditor", "Path:")));
    pathLine->addWidget(views.url, 1);
    views.warnBeforeExecute = new QCheckBox(QCoreApplication::translate("RequestEditor", "Warn before execute"));
    views.warnBeforeExecute->setToolTip(QCoreApplication::translate("RequestEditor", "Ask for confirmation before every sending of this request, also within a chain run."));
    pathLine->addWidget(views.warnBeforeExecute);
    layout->addLayout(pathLine);

    auto *tabs = new QTabWidget();
    views.requestTabs = tabs;
    views.query = createRowTable();
    views.headers = createRowTable();
    views.requestInherited = createInheritedTable();
    tabs->addTab(createRowEditor(views.query), QCoreApplication::translate("RequestEditor", "Query"));
    tabs->addTab(createHeaderEditor(views.headers, views.requestInherited), QCoreApplication::translate("RequestEditor", "Headers"));
    tabs->addTab(createBodyEditor(), QCoreApplication::translate("RequestEditor", "Body"));
    views.requestAuth = new AuthEditor(true);
    views.requestAuth->changed = editorChanged;
    tabs->addTab(views.requestAuth, QCoreApplication::translate("RequestEditor", "Auth"));
    layout->addWidget(tabs);

    views.url->returnPressed = requestSend;
    QObject::connect(views.send, &QPushButton::clicked, editor, requestSend);
    QObject::connect(views.cancel, &QPushButton::clicked, editor, []() { bridgeCancelRequested(); });
    QObject::connect(views.method, &QComboBox::currentTextChanged, editor, editorChanged);
    QObject::connect(views.warnBeforeExecute, &QCheckBox::toggled, editor, editorChanged);
    QObject::connect(views.url, &QPlainTextEdit::textChanged, editor, editorChanged);
    watchTable(views.query, editorChanged);
    watchTable(views.headers, editorChanged);
    watchTable(views.requestInherited, editorChanged);
    return editor;
}

QListWidgetItem *listItem(const QString &text, const QString &id) {
    auto *item = new QListWidgetItem(text);
    item->setData(Qt::UserRole, id);
    return item;
}

QString environmentText(const QJsonObject &environment) {
    const QString label = environment[QStringLiteral("label")].toString();
    return environment[QStringLiteral("modified")].toBool() ? QCoreApplication::translate("APIEditor", "%1 •").arg(label) : label;
}

QJsonArray environmentValueRows() {
    QJsonArray values;
    for (int row = 0; row < views.environmentValues->rowCount(); ++row) {
        QJsonObject value;
        value[QStringLiteral("set")] = views.environmentValues->item(row, 0)->checkState() == Qt::Checked;
        value[QStringLiteral("variable")] = views.environmentValues->item(row, 1)->data(Qt::UserRole).toString();
        value[QStringLiteral("name")] = views.environmentValues->item(row, 1)->text();
        value[QStringLiteral("value")] = views.environmentValues->item(row, 2)->text();
        values.append(value);
    }
    return values;
}

constexpr char secretMaskText[] = "••••••••";

// showEnvironmentSecrets fills the table of secret values of the shown
// environment. Values are masked (SEC-010); only revealedSecret is shown with
// revealedValue (SEC-011).
void showEnvironmentSecrets(const QString &revealedValue = QString()) {
    const QJsonObject states = views.secretStates[views.apiEnvironmentID].toObject();
    const QSignalBlocker blocker(views.environmentSecrets);
    views.environmentSecrets->setRowCount(0);
    for (const QJsonValue &value : views.apiSecrets) {
        const QJsonObject declaration = value.toObject();
        const QString id = declaration[QStringLiteral("id")].toString();
        const int row = views.environmentSecrets->rowCount();
        views.environmentSecrets->insertRow(row);
        auto *name = readOnlyItem(declaration[QStringLiteral("name")].toString());
        name->setData(Qt::UserRole, id);
        views.environmentSecrets->setItem(row, 0, name);
        auto *item = new QTableWidgetItem();
        if (id == views.revealedSecret && !revealedValue.isNull()) {
            item->setText(revealedValue);
        } else if (states[id].toBool()) {
            item->setText(QString::fromUtf8(secretMaskText));
        } else {
            item->setText(QCoreApplication::translate("APIEditor", "not set"));
            QFont font = item->font();
            font.setItalic(true);
            item->setFont(font);
            item->setForeground(QApplication::palette().color(QPalette::PlaceholderText));
        }
        views.environmentSecrets->setItem(row, 1, item);
    }
    const bool editable = views.secretsAvailable && !views.apiEnvironmentID.isEmpty();
    views.environmentSecrets->setEnabled(editable);
    views.revealSecret->setEnabled(editable);
    views.clearSecret->setEnabled(editable);
    views.revealSecret->setText(views.revealedSecret.isEmpty() ? QCoreApplication::translate("APIEditor", "Reveal")
                                                               : QCoreApplication::translate("APIEditor", "Hide"));
}

// hideSecret masks a revealed secret value again (SEC-011).
void hideSecret() {
    if (!views.revealedSecret.isEmpty()) {
        views.revealedSecret.clear();
        showEnvironmentSecrets();
    }
}

QString currentSecretID() {
    const int row = views.environmentSecrets->currentRow();
    const QTableWidgetItem *item = row >= 0 ? views.environmentSecrets->item(row, 0) : nullptr;
    return item != nullptr ? item->data(Qt::UserRole).toString() : QString();
}

// SecretDelegate edits secret values without showing them. The value entered
// goes to Go and is never kept in the table.
class SecretDelegate : public QStyledItemDelegate {
public:
    using QStyledItemDelegate::QStyledItemDelegate;

    QWidget *createEditor(QWidget *parent, const QStyleOptionViewItem &, const QModelIndex &) const override {
        auto *edit = new QLineEdit(parent);
        edit->setEchoMode(QLineEdit::Password);
        edit->setPlaceholderText(QCoreApplication::translate("APIEditor", "New value"));
        return edit;
    }

    void setEditorData(QWidget *, const QModelIndex &) const override {}

    void setModelData(QWidget *editor, QAbstractItemModel *, const QModelIndex &index) const override {
        const QString value = static_cast<QLineEdit *>(editor)->text();
        const QTableWidgetItem *name = views.environmentSecrets->item(index.row(), 0);
        if (value.isEmpty() || name == nullptr) {
            return;
        }
        sendCommand({{"command", "set_secret"}, {"id", name->data(Qt::UserRole).toString()},
                     {"environment", views.apiEnvironmentID}, {"value", value}});
    }
};

// showBaseURLProblem marks the base URL field and states problem, or removes
// the mark if problem is empty (ENV-016, ENV-017).
void showBaseURLProblem(const QString &problem) {
    QPalette palette;
    palette.setColor(QPalette::WindowText, errorColor());
    views.environmentBaseURLProblem->setPalette(palette);
    views.environmentBaseURLProblem->setText(problem);
    views.environmentBaseURLProblem->setToolTip(problem);
    views.environmentBaseURLProblem->setHidden(problem.isEmpty());
    markField(views.environmentBaseURL, !problem.isEmpty());
}

// loadEnvironment shows the environment in row of the environment list.
void loadEnvironment(int row) {
    views.loadingAPI = true;
    const QJsonObject environment = row >= 0 && row < views.apiEnvironments.size() ? views.apiEnvironments.at(row).toObject() : QJsonObject();
    const bool base = environment[QStringLiteral("base")].toBool();
    views.apiEnvironmentID = environment[QStringLiteral("id")].toString();
    views.environmentProtected->setChecked(environment[QStringLiteral("protected")].toBool());
    views.environmentProtected->setEnabled(!base && !environment.isEmpty());
    views.environmentBaseURL->setText(environment[QStringLiteral("base_url")].toString());
    views.environmentBaseURL->setEnabled(!environment.isEmpty());
    const QJsonObject tls = environment[QStringLiteral("tls")].toObject();
    views.tlsVerify->setChecked(tls.isEmpty() || tls[QStringLiteral("verify")].toBool());
    QStringList caFiles;
    for (const QJsonValue &value : tls[QStringLiteral("ca_files")].toArray()) {
        caFiles.append(value.toString());
    }
    views.tlsCAFiles->setPlainText(caFiles.join(QLatin1Char('\n')));
    views.tlsCertFile->setText(tls[QStringLiteral("cert_file")].toString());
    views.tlsKeyFile->setText(tls[QStringLiteral("key_file")].toString());
    views.tlsKeySecret->clear();
    views.tlsKeySecret->addItem(QCoreApplication::translate("APIEditor", "None"), QString());
    for (const QJsonValue &value : views.apiSecrets) {
        views.tlsKeySecret->addItem(value.toObject()[QStringLiteral("name")].toString(), value.toObject()[QStringLiteral("id")].toString());
    }
    views.tlsKeySecret->setCurrentIndex(qMax(0, views.tlsKeySecret->findData(tls[QStringLiteral("key_password_secret")].toString())));
    views.tlsInherited->setHidden(base || tls[QStringLiteral("own")].toBool());
    showBaseURLProblem(environment[QStringLiteral("base_url_problem")].toString());
    // The base environment can be renamed but not deleted (ENV-013, ENV-014).
    views.renameEnvironment->setEnabled(!environment.isEmpty());
    views.deleteEnvironment->setEnabled(!base && !environment.isEmpty());
    views.environmentValues->setRowCount(0);
    for (const QJsonValue &value : environment[QStringLiteral("values")].toArray()) {
        const QJsonObject entry = value.toObject();
        const int line = views.environmentValues->rowCount();
        views.environmentValues->insertRow(line);
        views.environmentValues->setItem(line, 0, checkItem(entry[QStringLiteral("set")].toBool()));
        auto *name = readOnlyItem(entry[QStringLiteral("name")].toString());
        name->setData(Qt::UserRole, entry[QStringLiteral("variable")].toString());
        views.environmentValues->setItem(line, 1, name);
        views.environmentValues->setItem(line, 2, new QTableWidgetItem(entry[QStringLiteral("value")].toString()));
    }
    setEditorRows(views.environmentHeaders, environment[QStringLiteral("headers")].toArray());
    views.environmentHeaders->setEnabled(!environment.isEmpty());
    views.revealedSecret.clear();
    showEnvironmentSecrets();
    views.loadingAPI = false;
}

// environmentChanged sends the edited environment to Go and keeps it for
// showing it again.
void environmentChanged() {
    const int row = views.environmentList->currentRow();
    if (views.loadingAPI || row < 0 || row >= views.apiEnvironments.size()) {
        return;
    }
    QJsonObject environment = views.apiEnvironments.at(row).toObject();
    QJsonObject state;
    state[QStringLiteral("protected")] = views.environmentProtected->isChecked();
    state[QStringLiteral("base_url")] = views.environmentBaseURL->text().trimmed();
    state[QStringLiteral("values")] = environmentValueRows();
    state[QStringLiteral("headers")] = rowsToJson(views.environmentHeaders);
    QJsonObject tls;
    tls[QStringLiteral("verify")] = views.tlsVerify->isChecked();
    QJsonArray caFiles;
    for (const QString &line : views.tlsCAFiles->toPlainText().split(QLatin1Char('\n'))) {
        if (!line.trimmed().isEmpty()) {
            caFiles.append(line.trimmed());
        }
    }
    tls[QStringLiteral("ca_files")] = caFiles;
    tls[QStringLiteral("cert_file")] = views.tlsCertFile->text().trimmed();
    tls[QStringLiteral("key_file")] = views.tlsKeyFile->text().trimmed();
    tls[QStringLiteral("key_password_secret")] = views.tlsKeySecret->currentData().toString();
    state[QStringLiteral("tls")] = tls;
    tls[QStringLiteral("own")] = true;
    environment[QStringLiteral("tls")] = tls;
    environment[QStringLiteral("headers")] = state[QStringLiteral("headers")];
    environment[QStringLiteral("protected")] = state[QStringLiteral("protected")];
    environment[QStringLiteral("base_url")] = state[QStringLiteral("base_url")];
    environment[QStringLiteral("values")] = state[QStringLiteral("values")];
    views.apiEnvironments[row] = environment;
    sendCommand({{"command", "edit_environment"}, {"id", environment[QStringLiteral("id")].toString()}, {"state", state}});
}

void apiChanged() {
    if (views.loadingAPI || views.apiID.isEmpty()) {
        return;
    }
    QJsonObject state;
    state[QStringLiteral("headers")] = rowsToJson(views.apiHeaders);
    state[QStringLiteral("auth")] = views.apiAuth->state();
    QJsonObject settings;
    settings[QStringLiteral("timeout_ms")] = views.apiTimeout->value();
    settings[QStringLiteral("follow_redirects")] = views.apiFollowRedirects->isChecked();
    settings[QStringLiteral("max_redirects")] = views.apiMaxRedirects->value();
    settings[QStringLiteral("cookies")] = views.apiCookies->isChecked();
    settings[QStringLiteral("proxy")] = views.apiProxy->text().trimmed();
    state[QStringLiteral("settings")] = settings;
    sendCommand({{"command", "edit_api"}, {"id", views.apiID}, {"state", state}});
}

QString currentID(QListWidget *list) {
    const QListWidgetItem *item = list->currentItem();
    return item != nullptr ? item->data(Qt::UserRole).toString() : QString();
}

QWidget *createListEditor(QListWidget *list, QPushButton *add, QPushButton *rename, QPushButton *remove) {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    layout->setContentsMargins(0, 0, 0, 0);
    layout->addWidget(list);
    auto *buttons = new QHBoxLayout();
    buttons->addWidget(add);
    buttons->addWidget(rename);
    buttons->addWidget(remove);
    buttons->addStretch();
    layout->addLayout(buttons);
    return container;
}

QWidget *createAPIEditor() {
    auto *editor = new QWidget();
    auto *layout = new QVBoxLayout(editor);
    layout->setContentsMargins(0, 0, 0, 0);
    auto *tabs = new QTabWidget();

    auto *environments = new QWidget();
    auto *environmentsLayout = new QVBoxLayout(environments);
    views.environmentList = new QListWidget();
    auto *addEnvironment = new QPushButton(QCoreApplication::translate("APIEditor", "Add…"));
    views.renameEnvironment = new QPushButton(QCoreApplication::translate("APIEditor", "Rename…"));
    views.deleteEnvironment = new QPushButton(QCoreApplication::translate("APIEditor", "Delete…"));
    environmentsLayout->addWidget(createListEditor(views.environmentList, addEnvironment, views.renameEnvironment, views.deleteEnvironment), 1);
    auto *form = new QVBoxLayout();
    views.environmentProtected = new QCheckBox(QCoreApplication::translate("APIEditor", "Protected"));
    views.environmentProtected->setToolTip(QCoreApplication::translate("APIEditor", "Requests with methods other than GET, HEAD and OPTIONS require confirmation."));
    form->addWidget(views.environmentProtected);
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Base URL:")));
    views.environmentBaseURL = new TemplateEdit(true);
    views.environmentBaseURL->setPlaceholderText(QCoreApplication::translate("APIEditor", "https://api.example.org"));
    form->addWidget(views.environmentBaseURL);
    views.environmentBaseURLProblem = new QLabel();
    // A single line that may be narrower than its text keeps the layout of
    // the API editor; a wrapping label would shrink the environment list.
    views.environmentBaseURLProblem->setSizePolicy(QSizePolicy::Ignored, QSizePolicy::Fixed);
    views.environmentBaseURLProblem->hide();
    form->addWidget(views.environmentBaseURLProblem);
    // Leaving the base URL field or confirming it with Enter lets Go complete
    // it (ENV-015).
    views.environmentBaseURL->returnPressed = [] {
        if (!views.apiEnvironmentID.isEmpty()) {
            sendCommand({{"command", "leave_base_url"}, {"id", views.apiEnvironmentID}});
        }
    };
    new FocusOutFilter(
        views.environmentBaseURL, [] { views.baseURLEnvironment = views.apiEnvironmentID; },
        [] {
            if (!views.baseURLEnvironment.isEmpty()) {
                sendCommand({{"command", "leave_base_url"}, {"id", views.baseURLEnvironment}});
            }
        });
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Values of the variables:")));
    views.environmentValues = new QTableWidget(0, 3);
    views.environmentValues->setHorizontalHeaderLabels({
        QCoreApplication::translate("APIEditor", "Set"),
        QCoreApplication::translate("APIEditor", "Variable"),
        QCoreApplication::translate("APIEditor", "Value"),
    });
    views.environmentValues->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    views.environmentValues->horizontalHeader()->setStretchLastSection(true);
    views.environmentValues->verticalHeader()->hide();
    form->addWidget(views.environmentValues);
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Values of the secrets:")));
    views.environmentSecrets = new QTableWidget(0, 2);
    views.environmentSecrets->setHorizontalHeaderLabels({
        QCoreApplication::translate("APIEditor", "Secret"),
        QCoreApplication::translate("APIEditor", "Value"),
    });
    views.environmentSecrets->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    views.environmentSecrets->horizontalHeader()->setStretchLastSection(true);
    views.environmentSecrets->verticalHeader()->hide();
    views.environmentSecrets->setItemDelegateForColumn(1, new SecretDelegate(views.environmentSecrets));
    form->addWidget(views.environmentSecrets);
    auto *secretButtons = new QHBoxLayout();
    views.revealSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Reveal"));
    views.clearSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Clear"));
    secretButtons->addWidget(views.revealSecret);
    secretButtons->addWidget(views.clearSecret);
    secretButtons->addStretch();
    form->addLayout(secretButtons);
    views.secretStatus = new QLabel();
    views.secretStatus->setWordWrap(true);
    views.secretStatus->hide();
    form->addWidget(views.secretStatus);
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Headers of the environment:")));
    views.environmentHeaders = createRowTable();
    form->addWidget(createRowEditor(views.environmentHeaders));
    auto *tlsBox = new QGroupBox(QCoreApplication::translate("APIEditor", "TLS"));
    auto *tlsForm = new QFormLayout(tlsBox);
    tlsForm->setRowWrapPolicy(QFormLayout::WrapAllRows);
    views.tlsInherited = new QLabel(QCoreApplication::translate("APIEditor", "The TLS settings of the base environment apply until they are changed here."));
    views.tlsInherited->setWordWrap(true);
    tlsForm->addRow(views.tlsInherited);
    views.tlsVerify = new QCheckBox(QCoreApplication::translate("APIEditor", "Verify server certificates"));
    tlsForm->addRow(views.tlsVerify);
    views.tlsCAFiles = new QPlainTextEdit();
    views.tlsCAFiles->setPlaceholderText(QCoreApplication::translate("APIEditor", "Additional CA files, one path per line"));
    views.tlsCAFiles->setFixedHeight(views.tlsCAFiles->fontMetrics().lineSpacing() * 3 + 12);
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "CA files:"), views.tlsCAFiles);
    views.tlsCertFile = new QLineEdit();
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "Client certificate:"), views.tlsCertFile);
    views.tlsKeyFile = new QLineEdit();
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "Client key:"), views.tlsKeyFile);
    views.tlsKeySecret = new QComboBox();
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "Key password secret:"), views.tlsKeySecret);
    form->addWidget(tlsBox);
    environmentsLayout->addLayout(form, 2);
    tabs->addTab(environments, QCoreApplication::translate("APIEditor", "Environments"));

    views.variableList = new QListWidget();
    auto *addVariable = new QPushButton(QCoreApplication::translate("APIEditor", "Add…"));
    auto *renameVariable = new QPushButton(QCoreApplication::translate("APIEditor", "Rename…"));
    auto *deleteVariable = new QPushButton(QCoreApplication::translate("APIEditor", "Delete…"));
    tabs->addTab(createListEditor(views.variableList, addVariable, renameVariable, deleteVariable), QCoreApplication::translate("APIEditor", "Variables"));

    views.secretList = new QListWidget();
    auto *addSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Add…"));
    auto *renameSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Rename…"));
    auto *deleteSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Delete…"));
    tabs->addTab(createListEditor(views.secretList, addSecret, renameSecret, deleteSecret), QCoreApplication::translate("APIEditor", "Secrets"));
    QObject::connect(addSecret, &QPushButton::clicked, editor, []() {
        const QString name = askName(QCoreApplication::translate("APIEditor", "New secret"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_secret"}, {"id", views.apiID}, {"name", name}});
        }
    });
    QObject::connect(renameSecret, &QPushButton::clicked, editor, []() {
        const QListWidgetItem *item = views.secretList->currentItem();
        if (item == nullptr) {
            return;
        }
        const QString name = askName(QCoreApplication::translate("APIEditor", "Rename secret"), QCoreApplication::translate("Workspace", "Name:"), item->text());
        if (!name.isEmpty()) {
            sendCommand({{"command", "rename_secret"}, {"id", item->data(Qt::UserRole).toString()}, {"name", name}});
        }
    });
    QObject::connect(deleteSecret, &QPushButton::clicked, editor, []() {
        if (const QString id = currentID(views.secretList); !id.isEmpty()) {
            sendCommand({{"command", "delete_secret"}, {"id", id}});
        }
    });
    QObject::connect(views.revealSecret, &QPushButton::clicked, editor, []() {
        if (!views.revealedSecret.isEmpty()) {
            hideSecret();
            return;
        }
        if (const QString id = currentSecretID(); !id.isEmpty()) {
            sendCommand({{"command", "reveal_secret"}, {"id", id}, {"environment", views.apiEnvironmentID}});
        }
    });
    QObject::connect(views.clearSecret, &QPushButton::clicked, editor, []() {
        if (const QString id = currentSecretID(); !id.isEmpty()) {
            sendCommand({{"command", "clear_secret"}, {"id", id}, {"environment", views.apiEnvironmentID}});
        }
    });
    // Leaving the revealed value hides it again (SEC-011).
    QObject::connect(views.environmentSecrets, &QTableWidget::currentCellChanged, editor, [](int row, int, int previous, int) {
        if (row != previous) {
            hideSecret();
        }
    });

    views.apiHeaders = createRowTable();
    tabs->addTab(createRowEditor(views.apiHeaders), QCoreApplication::translate("APIEditor", "Headers"));
    views.apiAuth = new AuthEditor(false);
    views.apiAuth->changed = apiChanged;
    tabs->addTab(views.apiAuth, QCoreApplication::translate("APIEditor", "Auth"));
    auto *settings = new QWidget();
    auto *settingsForm = new QFormLayout(settings);
    settingsForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
    views.apiTimeout = new QSpinBox();
    views.apiTimeout->setRange(0, 3600000);
    views.apiTimeout->setSuffix(QCoreApplication::translate("APIEditor", " ms"));
    settingsForm->addRow(QCoreApplication::translate("APIEditor", "Timeout:"), views.apiTimeout);
    views.apiFollowRedirects = new QCheckBox(QCoreApplication::translate("APIEditor", "Follow redirects"));
    settingsForm->addRow(views.apiFollowRedirects);
    views.apiMaxRedirects = new QSpinBox();
    views.apiMaxRedirects->setRange(0, 100);
    settingsForm->addRow(QCoreApplication::translate("APIEditor", "At most:"), views.apiMaxRedirects);
    views.apiCookies = new QCheckBox(QCoreApplication::translate("APIEditor", "Store and send cookies"));
    auto *clearCookies = new QPushButton(QCoreApplication::translate("APIEditor", "Clear cookies"));
    clearCookies->setToolTip(QCoreApplication::translate("APIEditor", "Discards the cookies of the active environment."));
    views.clearCookies = clearCookies;
    settingsForm->addRow(views.apiCookies);
    settingsForm->addRow(QString(), clearCookies);
    views.apiProxy = new QLineEdit();
    views.apiProxy->setPlaceholderText(QCoreApplication::translate("APIEditor", "From HTTP_PROXY, HTTPS_PROXY and NO_PROXY"));
    settingsForm->addRow(QCoreApplication::translate("APIEditor", "Proxy:"), views.apiProxy);
    tabs->addTab(settings, QCoreApplication::translate("APIEditor", "Settings"));
    layout->addWidget(tabs);
    QObject::connect(views.apiTimeout, QOverload<int>::of(&QSpinBox::valueChanged), editor, apiChanged);
    QObject::connect(views.apiMaxRedirects, QOverload<int>::of(&QSpinBox::valueChanged), editor, apiChanged);
    QObject::connect(views.apiFollowRedirects, &QCheckBox::toggled, editor, apiChanged);
    QObject::connect(views.apiCookies, &QCheckBox::toggled, editor, apiChanged);
    QObject::connect(views.apiProxy, &QLineEdit::textEdited, editor, apiChanged);
    QObject::connect(clearCookies, &QPushButton::clicked, editor, []() { sendCommand({{"command", "clear_cookies"}, {"id", views.apiID}}); });
    QObject::connect(views.tlsVerify, &QCheckBox::toggled, editor, environmentChanged);
    QObject::connect(views.tlsCAFiles, &QPlainTextEdit::textChanged, editor, environmentChanged);
    QObject::connect(views.tlsCertFile, &QLineEdit::textEdited, editor, environmentChanged);
    QObject::connect(views.tlsKeyFile, &QLineEdit::textEdited, editor, environmentChanged);
    QObject::connect(views.tlsKeySecret, QOverload<int>::of(&QComboBox::activated), editor, environmentChanged);

    QObject::connect(views.environmentList, &QListWidget::currentRowChanged, editor, loadEnvironment);
    QObject::connect(views.environmentProtected, &QCheckBox::toggled, editor, environmentChanged);
    QObject::connect(views.environmentBaseURL, &QPlainTextEdit::textChanged, editor, environmentChanged);
    QObject::connect(views.environmentValues, &QTableWidget::itemChanged, editor, [](QTableWidgetItem *item) {
        if (views.loadingAPI) {
            return;
        }
        // Editing a value sets it.
        if (item->column() == 2) {
            views.loadingAPI = true;
            views.environmentValues->item(item->row(), 0)->setCheckState(Qt::Checked);
            views.loadingAPI = false;
        }
        environmentChanged();
    });
    watchTable(views.apiHeaders, apiChanged);
    watchTable(views.environmentHeaders, environmentChanged);
    QObject::connect(addEnvironment, &QPushButton::clicked, editor, []() {
        const QString name = askName(QCoreApplication::translate("APIEditor", "New environment"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_environment"}, {"id", views.apiID}, {"name", name}});
        }
    });
    QObject::connect(views.renameEnvironment, &QPushButton::clicked, editor, []() {
        const int row = views.environmentList->currentRow();
        if (row < 0 || row >= views.apiEnvironments.size()) {
            return;
        }
        const QJsonObject environment = views.apiEnvironments.at(row).toObject();
        const QString name = askName(QCoreApplication::translate("APIEditor", "Rename environment"), QCoreApplication::translate("Workspace", "Name:"),
                                     environment[QStringLiteral("name")].toString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "rename_environment"}, {"id", environment[QStringLiteral("id")].toString()}, {"name", name}});
        }
    });
    QObject::connect(views.deleteEnvironment, &QPushButton::clicked, editor, []() {
        if (const QString id = currentID(views.environmentList); !id.isEmpty()) {
            sendCommand({{"command", "delete_environment"}, {"id", id}});
        }
    });
    QObject::connect(addVariable, &QPushButton::clicked, editor, []() {
        const QString name = askName(QCoreApplication::translate("APIEditor", "New variable"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_variable"}, {"id", views.apiID}, {"name", name}});
        }
    });
    QObject::connect(renameVariable, &QPushButton::clicked, editor, []() {
        const QListWidgetItem *item = views.variableList->currentItem();
        if (item == nullptr) {
            return;
        }
        const QString name = askName(QCoreApplication::translate("APIEditor", "Rename variable"), QCoreApplication::translate("Workspace", "Name:"), item->text());
        if (!name.isEmpty()) {
            sendCommand({{"command", "rename_variable"}, {"id", item->data(Qt::UserRole).toString()}, {"name", name}});
        }
    });
    QObject::connect(deleteVariable, &QPushButton::clicked, editor, []() {
        if (const QString id = currentID(views.variableList); !id.isEmpty()) {
            sendCommand({{"command", "delete_variable"}, {"id", id}});
        }
    });
    return editor;
}

// requestName returns the name of the request id of the chain shown.
QString requestName(const QString &id) {
    for (const QJsonValue &value : views.chainRequests) {
        if (value.toObject()[QStringLiteral("id")].toString() == id) {
            return value.toObject()[QStringLiteral("name")].toString();
        }
    }
    return QCoreApplication::translate("ChainEditor", "(removed)");
}

// actionText returns the text of an action below the card of its source
// request, naming its target request.
QString actionText(const QJsonObject &action) {
    const QString text = QCoreApplication::translate("ChainEditor", "    ↓ to %1: %2").arg(requestName(action[QStringLiteral("to")].toString()), action[QStringLiteral("label")].toString());
    return action[QStringLiteral("invalid")].toBool() ? QCoreApplication::translate("ChainEditor", "%1   (invalid: the source no longer comes before the target)").arg(text) : text;
}

// showChainSteps shows the requests of the chain as cards and below each card
// the actions from its response into later requests (CHN-002, CHN-016,
// CHN-018).
void showChainSteps() {
    const QString selected = currentID(views.chainSteps);
    views.chainSteps->clear();
    QFont bold = views.chainSteps->font();
    bold.setBold(true);
    QJsonArray remaining = views.chainActions;
    for (const QJsonValue &value : views.chainRequests) {
        const QJsonObject request = value.toObject();
        const QString id = request[QStringLiteral("id")].toString();
        QString text = QStringLiteral("%1  %2").arg(request[QStringLiteral("method")].toString(), request[QStringLiteral("name")].toString());
        if (request[QStringLiteral("warn")].toBool()) {
            text = QCoreApplication::translate("ChainEditor", "%1   (warn before execute)").arg(text);
        }
        auto *card = new QListWidgetItem(text, views.chainSteps);
        card->setFont(bold);
        card->setBackground(views.chainSteps->palette().color(QPalette::AlternateBase));
        card->setData(Qt::UserRole, QString());
        card->setData(Qt::UserRole + 1, id);
        for (qsizetype idx = 0; idx < remaining.size();) {
            const QJsonObject action = remaining.at(idx).toObject();
            if (action[QStringLiteral("from")].toString() != id) {
                ++idx;
                continue;
            }
            auto *row = new QListWidgetItem(actionText(action), views.chainSteps);
            row->setData(Qt::UserRole, action[QStringLiteral("id")].toString());
            if (action[QStringLiteral("invalid")].toBool()) {
                row->setForeground(errorColor());
            }
            remaining.removeAt(idx);
        }
    }
    // Actions whose source request is no longer in the chain follow at the end.
    for (const QJsonValue &value : remaining) {
        const QJsonObject action = value.toObject();
        auto *row = new QListWidgetItem(actionText(action), views.chainSteps);
        row->setData(Qt::UserRole, action[QStringLiteral("id")].toString());
        row->setForeground(errorColor());
    }
    for (int row = 0; row < views.chainSteps->count(); ++row) {
        if (!selected.isEmpty() && views.chainSteps->item(row)->data(Qt::UserRole).toString() == selected) {
            views.chainSteps->setCurrentRow(row);
        }
    }
}

// selectedAction returns the action selected in the chain editor, or an
// empty object.
QJsonObject selectedAction() {
    const QString id = currentID(views.chainSteps);
    for (const QJsonValue &value : views.chainActions) {
        if (value.toObject()[QStringLiteral("id")].toString() == id && !id.isEmpty()) {
            return value.toObject();
        }
    }
    return {};
}

// showActionDialog opens the dialog editing action, or a new action from the
// request selected in the chain editor if action is empty (CHN-003).
void showActionDialog(const QJsonObject &action) {
    if (views.chainRequests.size() < 2) {
        const QByteArray text = QCoreApplication::translate("ChainEditor", "An action needs two requests in the chain.").toUtf8();
        bridge_show_message(text.constData(), static_cast<size_t>(text.size()));
        return;
    }
    delete views.actionDialog;
    auto *dialog = new QDialog(mainWindow);
    views.actionDialog = dialog;
    dialog->setWindowTitle(action.isEmpty() ? QCoreApplication::translate("ChainEditor", "New action") : QCoreApplication::translate("ChainEditor", "Edit action"));
    auto *form = new QFormLayout(dialog);
    auto *from = new QComboBox();
    from->setObjectName(QStringLiteral("from"));
    auto *to = new QComboBox();
    to->setObjectName(QStringLiteral("to"));
    for (qsizetype idx = 0; idx + 1 < views.chainRequests.size(); ++idx) {
        const QJsonObject request = views.chainRequests.at(idx).toObject();
        from->addItem(request[QStringLiteral("name")].toString(), request[QStringLiteral("id")].toString());
    }
    // The target is a later request of the chain (CHN-016).
    const auto updateTargets = [from, to](const QString &selected) {
        to->clear();
        for (qsizetype idx = from->currentIndex() + 1; idx < views.chainRequests.size(); ++idx) {
            const QJsonObject request = views.chainRequests.at(idx).toObject();
            to->addItem(request[QStringLiteral("name")].toString(), request[QStringLiteral("id")].toString());
        }
        to->setCurrentIndex(qMax(0, to->findData(selected)));
    };
    QString fromID = action[QStringLiteral("from")].toString();
    if (fromID.isEmpty()) {
        const QListWidgetItem *card = views.chainSteps->currentItem();
        fromID = card != nullptr ? card->data(Qt::UserRole + 1).toString() : QString();
    }
    from->setCurrentIndex(qMax(0, from->findData(fromID)));
    updateTargets(action[QStringLiteral("to")].toString());
    QObject::connect(from, QOverload<int>::of(&QComboBox::currentIndexChanged), dialog, [updateTargets, to]() { updateTargets(to->currentData().toString()); });
    auto *source = new QComboBox();
    source->setObjectName(QStringLiteral("source"));
    source->addItem(QCoreApplication::translate("ChainEditor", "Body (JSONPath)"), QStringLiteral("body"));
    source->addItem(QCoreApplication::translate("ChainEditor", "Header"), QStringLiteral("header"));
    source->addItem(QCoreApplication::translate("ChainEditor", "Status"), QStringLiteral("status"));
    source->setCurrentIndex(qMax(0, source->findData(action[QStringLiteral("source")].toString())));
    auto *sourceExpression = new QLineEdit(action[QStringLiteral("source_expression")].toString());
    sourceExpression->setObjectName(QStringLiteral("source_expression"));
    sourceExpression->setPlaceholderText(QCoreApplication::translate("ChainEditor", "$.items[0].id or a header name"));
    auto *target = new QComboBox();
    target->setObjectName(QStringLiteral("target"));
    target->addItem(QCoreApplication::translate("ChainEditor", "Body (JSONPath)"), QStringLiteral("body"));
    target->addItem(QCoreApplication::translate("ChainEditor", "Query parameter"), QStringLiteral("query"));
    target->addItem(QCoreApplication::translate("ChainEditor", "Header"), QStringLiteral("header"));
    target->setCurrentIndex(qMax(0, target->findData(action[QStringLiteral("target")].toString())));
    auto *targetExpression = new QLineEdit(action[QStringLiteral("target_expression")].toString());
    targetExpression->setObjectName(QStringLiteral("target_expression"));
    targetExpression->setPlaceholderText(QCoreApplication::translate("ChainEditor", "$.id or a name"));
    auto *valueTemplate = new QLineEdit(action[QStringLiteral("template")].toString());
    valueTemplate->setObjectName(QStringLiteral("template"));
    valueTemplate->setPlaceholderText(QCoreApplication::translate("ChainEditor", "Optional, for example Bearer {{value}}"));
    const auto updateSource = [source, sourceExpression]() { sourceExpression->setEnabled(source->currentData().toString() != QLatin1String("status")); };
    QObject::connect(source, QOverload<int>::of(&QComboBox::currentIndexChanged), dialog, updateSource);
    updateSource();
    form->addRow(QCoreApplication::translate("ChainEditor", "From:"), from);
    form->addRow(QCoreApplication::translate("ChainEditor", "To:"), to);
    form->addRow(QCoreApplication::translate("ChainEditor", "Source:"), source);
    form->addRow(QString(), sourceExpression);
    form->addRow(QCoreApplication::translate("ChainEditor", "Target:"), target);
    form->addRow(QString(), targetExpression);
    form->addRow(QCoreApplication::translate("ChainEditor", "Value template:"), valueTemplate);
    views.actionProblem = new QLabel();
    views.actionProblem->setWordWrap(true);
    QPalette palette;
    palette.setColor(QPalette::WindowText, errorColor());
    views.actionProblem->setPalette(palette);
    views.actionProblem->hide();
    form->addRow(views.actionProblem);
    auto *buttons = new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel);
    form->addRow(buttons);
    const QString actionID = action[QStringLiteral("id")].toString();
    QObject::connect(buttons, &QDialogButtonBox::accepted, dialog, [=]() {
        QJsonObject state;
        state[QStringLiteral("from")] = from->currentData().toString();
        state[QStringLiteral("to")] = to->currentData().toString();
        state[QStringLiteral("source")] = source->currentData().toString();
        state[QStringLiteral("source_expression")] = sourceExpression->text().trimmed();
        state[QStringLiteral("target")] = target->currentData().toString();
        state[QStringLiteral("target_expression")] = targetExpression->text().trimmed();
        state[QStringLiteral("template")] = valueTemplate->text();
        sendCommand({{"command", "set_action"}, {"id", views.chainID}, {"action", actionID}, {"state", state}});
    });
    QObject::connect(buttons, &QDialogButtonBox::rejected, dialog, &QDialog::reject);
    QObject::connect(dialog, &QDialog::finished, dialog, &QObject::deleteLater);
    dialog->show();
}

QWidget *createChainEditor() {
    auto *editor = new QWidget();
    auto *layout = new QVBoxLayout(editor);
    layout->setContentsMargins(0, 0, 0, 0);
    views.chainSteps = new QListWidget();
    views.chainSteps->setSpacing(2);
    layout->addWidget(views.chainSteps, 1);
    views.runChainButton = new QPushButton(QCoreApplication::translate("ChainEditor", "Run chain"));
    QObject::connect(views.runChainButton, &QPushButton::clicked, editor, []() { sendCommand({{"command", "run_chain"}, {"id", views.chainID}}); });
    auto *runLine = new QHBoxLayout();
    runLine->addWidget(views.runChainButton);
    runLine->addStretch();
    layout->insertLayout(0, runLine);
    auto *buttons = new QHBoxLayout();
    views.addAction = new QPushButton(QCoreApplication::translate("ChainEditor", "Add action…"));
    views.editAction = new QPushButton(QCoreApplication::translate("ChainEditor", "Edit action…"));
    views.deleteAction = new QPushButton(QCoreApplication::translate("ChainEditor", "Delete action"));
    buttons->addWidget(views.addAction);
    buttons->addWidget(views.editAction);
    buttons->addWidget(views.deleteAction);
    buttons->addStretch();
    layout->addLayout(buttons);
    const auto updateButtons = []() {
        const bool action = !selectedAction().isEmpty();
        views.editAction->setEnabled(action);
        views.deleteAction->setEnabled(action);
    };
    QObject::connect(views.chainSteps, &QListWidget::currentRowChanged, editor, updateButtons);
    QObject::connect(views.addAction, &QPushButton::clicked, editor, []() { showActionDialog({}); });
    QObject::connect(views.editAction, &QPushButton::clicked, editor, []() { showActionDialog(selectedAction()); });
    QObject::connect(views.chainSteps, &QListWidget::itemDoubleClicked, editor, []() {
        if (const QJsonObject action = selectedAction(); !action.isEmpty()) {
            showActionDialog(action);
        }
    });
    QObject::connect(views.deleteAction, &QPushButton::clicked, editor, []() {
        if (const QJsonObject action = selectedAction(); !action.isEmpty()) {
            sendCommand({{"command", "delete_action"}, {"id", views.chainID}, {"action", action[QStringLiteral("id")].toString()}});
        }
    });
    return editor;
}

// createEditorColumn creates the middle column, which shows the editor of
// the selected request, API or chain below its title.
QWidget *createEditorColumn() {
    auto *column = new QWidget();
    auto *layout = new QVBoxLayout(column);
    views.editorTitle = new ElidedLabel(1);
    QFont titleFont = views.editorTitle->font();
    titleFont.setBold(true);
    views.editorTitle->setFont(titleFont);
    layout->addWidget(views.editorTitle);
    views.editors = new QStackedWidget();
    views.editors->addWidget(createRequestEditor());
    views.editors->addWidget(createAPIEditor());
    views.editors->addWidget(createChainEditor());
    layout->addWidget(views.editors);
    return column;
}

QTableWidget *createReadOnlyTable(const QStringList &labels) {
    auto *table = new QTableWidget(0, static_cast<int>(labels.size()));
    table->setHorizontalHeaderLabels(labels);
    table->setEditTriggers(QAbstractItemView::NoEditTriggers);
    table->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    table->horizontalHeader()->setStretchLastSection(true);
    table->verticalHeader()->hide();
    return table;
}

// markSearchError underlines the character of the search field at offset,
// or removes the mark if offset is negative (SRCH-004).
void markSearchError(int offset) {
    QList<QInputMethodEvent::Attribute> attributes;
    if (offset >= 0 && !views.searchField->text().isEmpty()) {
        const int position = qMin(offset, static_cast<int>(views.searchField->text().length()) - 1);
        QTextCharFormat format;
        format.setUnderlineStyle(QTextCharFormat::WaveUnderline);
        format.setUnderlineColor(QColor(0xe0, 0x30, 0x30));
        format.setBackground(QColor(0xe0, 0x30, 0x30, 80));
        attributes.append(QInputMethodEvent::Attribute(QInputMethodEvent::TextFormat, position - views.searchField->cursorPosition(), 1, format));
    }
    QInputMethodEvent event(QString(), attributes);
    QCoreApplication::sendEvent(views.searchField, &event);
}

// updateSearchStatus shows the number of matches and the selected one
// (SRCH-008, SRCH-011).
void updateSearchStatus() {
    QString status;
    if (views.searchCount < 0) {
        status = QCoreApplication::translate("Search", "Searching…");
    } else if (views.searchField->text().isEmpty()) {
        status.clear();
    } else if (views.searchCount == 0) {
        status = QCoreApplication::translate("Search", "No matches");
    } else if (views.searchCurrent < 0) {
        status = views.searchCount == 1 ? QCoreApplication::translate("Search", "1 match")
                                         : QCoreApplication::translate("Search", "%1 matches").arg(views.searchCount);
    } else {
        status = QCoreApplication::translate("Search", "%1 of %2").arg(views.searchCurrent + 1).arg(views.searchCount);
    }
    if (views.searchCount >= 0 && views.searchTotal > 0) {
        status += QCoreApplication::translate("Search", " (%1 in the complete body)").arg(views.searchTotal);
    }
    views.searchStatus->setText(status);
    views.previousMatch->setEnabled(views.searchCount > 0);
    views.nextMatch->setEnabled(views.searchCount > 0);
}

// startSearch searches the shown response with the state of the search bar,
// or removes the highlighting if the search field is empty.
void startSearch() {
    views.searchTimer->stop();
    ++views.searchSerial;
    views.searchCurrent = -1;
    views.searchTotal = 0;
    views.searchField->setToolTip(QString());
    markSearchError(-1);
    views.responseView->setSearch(0, {});
    const QString mode = views.searchMode->currentData().toString();
    views.matchCase->setEnabled(mode == QLatin1String("text"));
    if (views.searchField->text().isEmpty()) {
        views.searchCount = 0;
        updateSearchStatus();
        return;
    }
    views.searchCount = -1;
    updateSearchStatus();
    sendCommand({{"command", "search"},
                 {"state", QJsonObject{{"mode", mode},
                                       {"expression", views.searchField->text()},
                                       {"case_sensitive", views.matchCase->isChecked()},
                                       {"all", views.viewAll->isChecked()},
                                       {"serial", views.searchSerial}}}});
}

// searchChanged searches again after the user changed the search; only
// then a search expands restored fold regions (RSP-032, SRCH-009, SRCH-010).
void searchChanged() {
    views.searchTimer->stop();
    views.responseView->keepCollapsed(false);
    startSearch();
}

// moveToMatch selects the next match, or the previous one if backwards is
// set, and returns its line, or -1 (SRCH-008).
int moveToMatch(bool backwards) {
    if (views.searchCount <= 0) {
        return -1;
    }
    if (views.searchCurrent < 0) {
        views.searchCurrent = backwards ? views.searchCount - 1 : 0;
    } else {
        views.searchCurrent = (views.searchCurrent + (backwards ? views.searchCount - 1 : 1)) % views.searchCount;
    }
    updateSearchStatus();
    return views.responseView->goToMatch(views.searchCurrent);
}

QHBoxLayout *createSearchBar(QWidget *parent) {
    views.searchMode = new QComboBox();
    views.searchMode->addItem(QCoreApplication::translate("Search", "Text"), QStringLiteral("text"));
    views.searchMode->addItem(QCoreApplication::translate("Search", "Regex"), QStringLiteral("regexp"));
    views.searchMode->addItem(QCoreApplication::translate("Search", "JSONPath"), QStringLiteral("jsonpath"));
    views.searchMode->setToolTip(QCoreApplication::translate("Search", "Search mode"));
    views.searchField = new QLineEdit();
    views.searchField->setPlaceholderText(QCoreApplication::translate("Search", "Search the body"));
    views.searchField->setClearButtonEnabled(true);
    views.searchField->setMinimumWidth(60);
    views.matchCase = new QCheckBox(QCoreApplication::translate("Search", "Aa"));
    views.matchCase->setToolTip(QCoreApplication::translate("Search", "Match case"));
    views.searchStatus = new QLabel();
    views.previousMatch = new QToolButton();
    views.previousMatch->setArrowType(Qt::UpArrow);
    views.previousMatch->setToolTip(QCoreApplication::translate("Search", "Previous match"));
    views.nextMatch = new QToolButton();
    views.nextMatch->setArrowType(Qt::DownArrow);
    views.nextMatch->setToolTip(QCoreApplication::translate("Search", "Next match"));
    views.searchTimer = new QTimer(parent);
    views.searchTimer->setSingleShot(true);
    views.searchTimer->setInterval(250);
    auto *bar = new QHBoxLayout();
    bar->addWidget(views.searchMode);
    bar->addWidget(views.searchField, 1);
    bar->addWidget(views.matchCase);
    bar->addWidget(views.searchStatus);
    bar->addWidget(views.previousMatch);
    bar->addWidget(views.nextMatch);
    QObject::connect(views.searchField, &QLineEdit::textChanged, parent, []() { views.searchTimer->start(); });
    QObject::connect(views.searchTimer, &QTimer::timeout, parent, searchChanged);
    QObject::connect(views.searchMode, &QComboBox::currentIndexChanged, parent, searchChanged);
    QObject::connect(views.matchCase, &QCheckBox::toggled, parent, searchChanged);
    QObject::connect(views.searchField, &QLineEdit::returnPressed, parent, []() {
        if (views.searchTimer->isActive()) {
            searchChanged();
            return;
        }
        moveToMatch(QApplication::keyboardModifiers().testFlag(Qt::ShiftModifier));
    });
    QObject::connect(views.previousMatch, &QToolButton::clicked, parent, []() { moveToMatch(true); });
    QObject::connect(views.nextMatch, &QToolButton::clicked, parent, []() { moveToMatch(false); });
    updateSearchStatus();
    return bar;
}

// saveResponseBody asks for a file and lets Go save the received body there
// (RSP-014).
void saveResponseBody() {
    if (!views.hasBody) {
        return;
    }
    const QString path = QFileDialog::getSaveFileName(mainWindow, QCoreApplication::translate("ResponseView", "Save body"), QString(), QString(),
                                                      nullptr, QFileDialog::DontUseNativeDialog);
    if (!path.isEmpty()) {
        sendCommand({{"command", "save_body"}, {"path", path}});
    }
}

// sendingOverlayDelay is how long a send operation runs before the overlay
// appears; a counter shown for a moment only could not be read.
constexpr int sendingOverlayDelay = 2000;

// SendingOverlay lies over the response column while a send operation runs
// longer than sendingOverlayDelay. It dims the previous response and shows
// the time elapsed since sending in large type, updated by a timer of the UI
// thread, and a Cancel button that acts like Cancel in the request row
// (MET-013, HTTP-009).
class SendingOverlay : public QWidget {
public:
    explicit SendingOverlay(QWidget *parent) : QWidget(parent) {
        auto *layout = new QVBoxLayout(this);
        layout->addStretch();
        elapsed = new QLabel();
        QFont font = elapsed->font();
        font.setPointSizeF(font.pointSizeF() * 2.5);
        font.setBold(true);
        elapsed->setFont(font);
        elapsed->setAlignment(Qt::AlignCenter);
        // A fixed width keeps the text in place while it counts.
        elapsed->setMinimumWidth(QFontMetrics(font).horizontalAdvance(text(999.9)));
        layout->addWidget(elapsed, 0, Qt::AlignHCenter);
        cancel = new QPushButton(QCoreApplication::translate("ResponseView", "Cancel"));
        layout->addWidget(cancel, 0, Qt::AlignHCenter);
        layout->addStretch();
        QObject::connect(cancel, &QPushButton::clicked, this, []() { bridgeCancelRequested(); });
        timer.setInterval(100);
        QObject::connect(&timer, &QTimer::timeout, this, [this]() { refresh(); });
        delay.setSingleShot(true);
        delay.setInterval(sendingOverlayDelay);
        QObject::connect(&delay, &QTimer::timeout, this, [this]() { appear(); });
        parent->installEventFilter(this);
        hide();
    }

    // start starts counting and shows the overlay after the delay.
    void start() {
        clock.start();
        delay.start();
    }

    // stop hides the overlay, or keeps it from appearing.
    void stop() {
        delay.stop();
        timer.stop();
        hide();
    }

    QString elapsedText() const {
        return elapsed->text();
    }

    bool waiting() const {
        return delay.isActive();
    }

    bool counting() const {
        return timer.isActive();
    }

    // expire lets the delay pass at once, if it is running.
    void expire() {
        if (delay.isActive()) {
            delay.stop();
            appear();
        }
    }

    // showElapsed shows the label for milliseconds elapsed.
    void showElapsed(qint64 milliseconds) {
        elapsed->setText(text(static_cast<double>(milliseconds) / 1000));
    }

    void clickCancel() {
        cancel->click();
    }

protected:
    bool eventFilter(QObject *watched, QEvent *event) override {
        if (event->type() == QEvent::Resize) {
            setGeometry(parentWidget()->rect());
        }
        return QWidget::eventFilter(watched, event);
    }

    void paintEvent(QPaintEvent *) override {
        QPainter painter(this);
        QColor dim = palette().color(QPalette::Window);
        dim.setAlpha(170);
        painter.fillRect(rect(), dim);
    }

private:
    // text returns the label for seconds, with one decimal.
    static QString text(double seconds) {
        return QCoreApplication::translate("ResponseView", "Sending… %1 s").arg(QString::number(seconds, 'f', 1));
    }

    void appear() {
        refresh();
        setGeometry(parentWidget()->rect());
        raise();
        show();
        timer.start();
    }

    void refresh() {
        showElapsed(clock.elapsed());
    }

    QLabel *elapsed = nullptr;
    QPushButton *cancel = nullptr;
    QTimer timer;
    QTimer delay;
    QElapsedTimer clock;
};

QWidget *createResponseView() {
    auto *view = new QWidget();
    auto *layout = new QVBoxLayout(view);
    auto *summary = new QHBoxLayout();
    views.status = new ElidedLabel(2);
    views.duration = new QLabel();
    views.size = new QLabel();
    views.received = new QLabel();
    views.received->setTextInteractionFlags(Qt::TextSelectableByMouse);
    summary->addWidget(views.status, 1);
    summary->addWidget(views.received);
    summary->addWidget(views.duration);
    summary->addWidget(views.size);
    views.notice = new QLabel();
    views.notice->setWordWrap(true);
    views.notice->hide();
    layout->addLayout(summary);
    layout->addWidget(views.notice);

    auto *tabs = new QTabWidget();
    auto *bodyTab = new QWidget();
    auto *bodyLayout = new QVBoxLayout(bodyTab);
    views.viewAll = new QCheckBox(QCoreApplication::translate("ResponseView", "View all"));
    views.viewAll->setToolTip(QCoreApplication::translate("ResponseView", "The body is long, so only its beginning is shown. Show the complete body."));
    views.viewAll->hide();
    views.responseView = new ResponseView();
    views.responsePath = new QLineEdit();
    views.responsePath->setReadOnly(true);
    views.responsePath->setPlaceholderText(QCoreApplication::translate("ResponseView", "Place the cursor on a value to see its JSONPath"));
    views.responsePath->hide();
    views.saveBody = new QPushButton(QCoreApplication::translate("ResponseView", "Save body…"));
    views.saveBody->setEnabled(false);
    views.binaryBody = new QLabel();
    views.binaryBody->setWordWrap(true);
    views.binaryBody->setAlignment(Qt::AlignLeft | Qt::AlignTop);
    views.binaryBody->hide();
    auto *bodyActions = new QHBoxLayout();
    bodyActions->addWidget(views.viewAll);
    bodyActions->addStretch();
    bodyActions->addWidget(views.saveBody);
    bodyLayout->addLayout(bodyActions);
    bodyLayout->addLayout(createSearchBar(view));
    bodyLayout->addWidget(views.binaryBody);
    bodyLayout->addWidget(views.responseView, 1);
    bodyLayout->addWidget(views.responsePath);
    views.pathTimer = new QTimer(view);
    views.pathTimer->setSingleShot(true);
    views.pathTimer->setInterval(150);
    QObject::connect(views.viewAll, &QCheckBox::toggled, view, [](bool all) {
        views.responseView->load(all);
        startSearch();
    });
    QObject::connect(views.saveBody, &QPushButton::clicked, view, saveResponseBody);
    QObject::connect(views.responseView, &QPlainTextEdit::cursorPositionChanged, view, []() {
        if (views.paths) {
            views.pathTimer->start();
        }
    });
    QObject::connect(views.pathTimer, &QTimer::timeout, view, []() {
        const QTextCursor cursor = views.responseView->textCursor();
        sendCommand({{"command", "response_path"}, {"line", cursor.blockNumber()}, {"column", cursor.positionInBlock()}});
    });

    views.responseHeaders = createReadOnlyTable({
        QCoreApplication::translate("ResponseView", "Name"),
        QCoreApplication::translate("ResponseView", "Value"),
    });
    views.metrics = createReadOnlyTable({
        QCoreApplication::translate("ResponseView", "Metric"),
        QCoreApplication::translate("ResponseView", "Value"),
    });
    views.effectiveRequest = new QPlainTextEdit();
    views.effectiveRequest->setReadOnly(true);
    views.effectiveRequest->setFont(QFontDatabase::systemFont(QFontDatabase::FixedFont));

    tabs->addTab(bodyTab, QCoreApplication::translate("ResponseView", "Body"));
    tabs->addTab(views.responseHeaders, QCoreApplication::translate("ResponseView", "Headers"));
    tabs->addTab(views.metrics, QCoreApplication::translate("ResponseView", "Metrics"));
    tabs->addTab(views.effectiveRequest, QCoreApplication::translate("ResponseView", "Effective request"));
    layout->addWidget(tabs);
    views.sendingOverlay = new SendingOverlay(view);
    return view;
}

QString formatDuration(qint64 microseconds) {
    return QCoreApplication::translate("ResponseView", "%1 ms").arg(QLocale().toString(microseconds / 1000.0, 'f', 1));
}

QString formatSize(qint64 bytes) {
    return QLocale().formattedDataSize(bytes);
}

void setRows(QTableWidget *table, const QList<QStringList> &rows) {
    table->setRowCount(static_cast<int>(rows.size()));
    for (int row = 0; row < rows.size(); ++row) {
        for (int column = 0; column < rows[row].size(); ++column) {
            table->setItem(row, column, new QTableWidgetItem(rows[row][column]));
        }
    }
}

QList<QStringList> metricRows(const QJsonObject &metrics) {
    const bool reused = metrics[QStringLiteral("reused")].toBool();
    const QString reusedText = QCoreApplication::translate("ResponseView", "reused connection");
    auto phase = [&](const char *key) {
        if (reused) {
            return reusedText;
        }
        const qint64 microseconds = metrics[QLatin1String(key)].toInteger();
        return microseconds > 0 ? formatDuration(microseconds) : QStringLiteral("–");
    };
    auto duration = [&](const char *key) { return formatDuration(metrics[QLatin1String(key)].toInteger()); };
    auto size = [&](const char *key) { return formatSize(metrics[QLatin1String(key)].toInteger()); };
    return {
        {QCoreApplication::translate("ResponseView", "Total"), duration("total_us")},
        {QCoreApplication::translate("ResponseView", "DNS lookup"), phase("dns_us")},
        {QCoreApplication::translate("ResponseView", "TCP connect"), phase("connect_us")},
        {QCoreApplication::translate("ResponseView", "TLS handshake"), phase("tls_us")},
        {QCoreApplication::translate("ResponseView", "Time to first byte"), duration("ttfb_us")},
        {QCoreApplication::translate("ResponseView", "Content download"), duration("download_us")},
        {QCoreApplication::translate("ResponseView", "Request headers"), size("request_header_bytes")},
        {QCoreApplication::translate("ResponseView", "Request body"), size("request_body_bytes")},
        {QCoreApplication::translate("ResponseView", "Response headers"), size("response_header_bytes")},
        {QCoreApplication::translate("ResponseView", "Response body (transferred)"), size("response_body_transferred_bytes")},
        {QCoreApplication::translate("ResponseView", "Response body (decoded)"), size("response_body_decoded_bytes")},
    };
}

// allMetricRows returns the metric rows of the response followed by those
// of every redirect followed before it (MET-006).
QList<QStringList> allMetricRows(const QJsonObject &metrics) {
    QList<QStringList> rows = metricRows(metrics);
    const QJsonArray hops = metrics[QStringLiteral("hops")].toArray();
    for (qsizetype idx = 0; idx < hops.size(); ++idx) {
        const QJsonObject hop = hops.at(idx).toObject();
        rows.append({QCoreApplication::translate("ResponseView", "Redirect %1").arg(idx + 1),
                     QCoreApplication::translate("ResponseView", "%1 %2 from %3")
                         .arg(hop[QStringLiteral("status")].toInt())
                         .arg(hop[QStringLiteral("reason")].toString(), hop[QStringLiteral("url")].toString())});
        for (QStringList row : metricRows(hop[QStringLiteral("metrics")].toObject())) {
            row[0] = QStringLiteral("    ") + row[0];
            rows.append(row);
        }
    }
    return rows;
}

constexpr int nameRole = Qt::UserRole + 2;

QIcon iconFor(const QString &kind) {
    QStyle *style = QApplication::style();
    if (kind == QLatin1String("api")) {
        return style->standardIcon(QStyle::SP_DriveNetIcon);
    }
    if (kind == QLatin1String("chain")) {
        return style->standardIcon(QStyle::SP_DirLinkIcon);
    }
    if (kind == QLatin1String("reference")) {
        return style->standardIcon(QStyle::SP_FileLinkIcon);
    }
    return style->standardIcon(QStyle::SP_FileIcon);
}

void addNodes(QStandardItem *parent, const QJsonArray &nodes) {
    for (const QJsonValue &value : nodes) {
        const QJsonObject node = value.toObject();
        const QString kind = node[QStringLiteral("kind")].toString();
        const QString name = node[QStringLiteral("name")].toString();
        const bool modified = node[QStringLiteral("modified")].toBool();
        auto *item = new QStandardItem(iconFor(kind), modified ? QCoreApplication::translate("WorkspaceTree", "%1 •").arg(name) : name);
        item->setData(node[QStringLiteral("id")].toString(), idRole);
        item->setData(kind, kindRole);
        item->setData(name, nameRole);
        item->setEditable(false);
        item->setDragEnabled(true);
        // Requests are dropped onto chains to add them, into APIs to move
        // them (CHN-014).
        item->setDropEnabled(kind == QLatin1String("api") || kind == QLatin1String("chain"));
        if (modified) {
            QFont font = item->font();
            font.setItalic(true);
            item->setFont(font);
            item->setToolTip(QCoreApplication::translate("WorkspaceTree", "Modified"));
        }
        parent->appendRow(item);
        addNodes(item, node[QStringLiteral("children")].toArray());
    }
}

QModelIndex findNode(const QString &id) {
    if (id.isEmpty() || views.workspaceModel->rowCount() == 0) {
        return {};
    }
    const QModelIndexList found = views.workspaceModel->match(
        views.workspaceModel->index(0, 0), idRole, id, 1, Qt::MatchExactly | Qt::MatchRecursive);
    return found.isEmpty() ? QModelIndex() : found.first();
}

void collectExpanded(const QModelIndex &parent, QJsonArray &ids) {
    for (int row = 0; row < views.workspaceModel->rowCount(parent); ++row) {
        const QModelIndex child = views.workspaceModel->index(row, 0, parent);
        if (views.workspaceTree->isExpanded(child)) {
            ids.append(child.data(idRole).toString());
        }
        collectExpanded(child, ids);
    }
}

QJsonArray expandedNodes() {
    QJsonArray ids;
    collectExpanded(QModelIndex(), ids);
    return ids;
}

bool rebuildingTree = false;

void reportExpansion() {
    if (!rebuildingTree) {
        sendCommand({{"command", "expansion"}, {"ids", expandedNodes()}});
    }
}

QWidget *createWorkspaceTree() {
    auto *tree = new WorkspaceTreeView();
    views.workspaceTree = tree;
    views.workspaceModel = new QStandardItemModel(tree);
    views.workspaceModel->invisibleRootItem()->setDropEnabled(true);
    tree->setModel(views.workspaceModel);
    tree->setHeaderHidden(true);
    tree->setDragEnabled(true);
    tree->setAcceptDrops(true);
    tree->setDropIndicatorShown(true);
    tree->setDragDropMode(QAbstractItemView::DragDrop);
    tree->setDefaultDropAction(Qt::MoveAction);
    tree->setContextMenuPolicy(Qt::CustomContextMenu);
    QObject::connect(tree->selectionModel(), &QItemSelectionModel::currentChanged, tree, [](const QModelIndex &current) {
        if (!rebuildingTree) {
            sendCommand({{"command", "select"}, {"id", current.isValid() ? current.data(idRole).toString() : QString()}});
        }
        updateActions();
    });
    QObject::connect(tree, &QTreeView::expanded, tree, reportExpansion);
    QObject::connect(tree, &QTreeView::collapsed, tree, reportExpansion);
    QObject::connect(tree, &QWidget::customContextMenuRequested, tree, [tree](const QPoint &position) {
        if (const QModelIndex index = tree->indexAt(position); index.isValid()) {
            tree->setCurrentIndex(index);
        }
        QMenu menu;
        menu.addAction(actions.newAPI);
        menu.addAction(actions.newChain);
        menu.addAction(actions.newRequest);
        if (selectedKind() == QLatin1String("chain")) {
            menu.addAction(actions.runChain);
        }
        if (!selectedID().isEmpty()) {
            menu.addSeparator();
            menu.addAction(actions.rename);
            menu.addAction(actions.duplicate);
            menu.addAction(actions.remove);
        }
        menu.exec(tree->viewport()->mapToGlobal(position));
    });
    return tree;
}

// createWorkspaceColumn creates the left column: the environment selector of
// the API owning the selected element (ENV-008) above the workspace tree.
QWidget *createWorkspaceColumn() {
    auto *column = new QWidget();
    auto *layout = new QVBoxLayout(column);
    layout->setContentsMargins(0, 0, 0, 0);
    auto *selector = new QHBoxLayout();
    views.environmentRow = selector;
    selector->addWidget(new QLabel(QCoreApplication::translate("Workspace", "Environment:")));
    views.environmentSelector = new QComboBox();
    // Long environment names never widen the column (PLAT-016).
    views.environmentSelector->setSizeAdjustPolicy(QComboBox::AdjustToMinimumContentsLengthWithIcon);
    views.environmentSelector->setMinimumContentsLength(8);
    views.environmentSelector->setEnabled(false);
    selector->addWidget(views.environmentSelector, 1);
    layout->addLayout(selector);
    views.insecureIndicator = new QLabel(QCoreApplication::translate("MainWindow", "TLS verification disabled"));
    views.insecureIndicator->setToolTip(QCoreApplication::translate("MainWindow", "The active environment accepts any server certificate."));
    QPalette insecurePalette;
    insecurePalette.setColor(QPalette::WindowText, errorColor());
    views.insecureIndicator->setPalette(insecurePalette);
    views.insecureIndicator->setSizePolicy(QSizePolicy::Ignored, QSizePolicy::Fixed);
    views.insecureIndicator->hide();
    layout->addWidget(views.insecureIndicator);
    layout->addWidget(createWorkspaceTree());
    QObject::connect(views.environmentSelector, QOverload<int>::of(&QComboBox::activated), column, [](int index) {
        sendCommand({{"command", "activate_environment"}, {"id", views.environmentAPI},
                     {"environment", views.environmentSelector->itemData(index).toString()}});
    });
    return column;
}

QAction *addAction(QMenu *menu, const QString &text, const QList<QKeySequence> &shortcuts, const std::function<void()> &handler) {
    auto *action = menu->addAction(text);
    action->setShortcuts(shortcuts);
    QObject::connect(action, &QAction::triggered, action, handler);
    return action;
}

// invokeOnFocus calls a standard editing slot such as undo on the focused
// text widget.
void invokeOnFocus(const char *slot) {
    if (QWidget *focus = QApplication::focusWidget()) {
        QMetaObject::invokeMethod(focus, slot);
    }
}

// Native file dialogs run outside the application and follow the system
// colors, so the dialogs of Qt are used, drawn in the configured widget style.
constexpr QFileDialog::Options fileDialogOptions = QFileDialog::DontUseNativeDialog;

// scaledPixmap returns the image as pixmap shown at size logical pixels,
// whatever its pixel size.
QPixmap scaledPixmap(const QByteArray &image, qreal size) {
    QPixmap pixmap;
    pixmap.loadFromData(image);
    if (!pixmap.isNull()) {
        pixmap.setDevicePixelRatio(pixmap.width() / size);
    }
    return pixmap;
}

// showAbout shows the About dialog with the image, the name, the version, the
// license and a link to the repository (PLAT-014, PLAT-015).
void showAbout() {
    auto *dialog = new QDialog(mainWindow);
    dialog->setWindowTitle(QCoreApplication::translate("About", "About Alviss"));
    dialog->setAttribute(Qt::WA_DeleteOnClose);
    auto *layout = new QVBoxLayout(dialog);
    auto *image = new QLabel();
    image->setPixmap(scaledPixmap(aboutImage, aboutSize));
    image->setAlignment(Qt::AlignCenter);
    layout->addWidget(image);
    auto *name = new QLabel(QCoreApplication::translate("About", "Alviss"));
    QFont font = name->font();
    font.setPointSizeF(font.pointSizeF() * 1.6);
    font.setBold(true);
    name->setFont(font);
    name->setAlignment(Qt::AlignCenter);
    layout->addWidget(name);
    for (const QString &text : {QCoreApplication::translate("About", "Version %1").arg(aboutVersion),
                                QCoreApplication::translate("About", "License: GPL-3.0-only")}) {
        auto *label = new QLabel(text);
        label->setAlignment(Qt::AlignCenter);
        label->setTextInteractionFlags(Qt::TextSelectableByMouse);
        layout->addWidget(label);
    }
    auto *link = new QLabel(QStringLiteral("<a href=\"https://github.com/nightwulf/alviss\">https://github.com/nightwulf/alviss</a>"));
    link->setAlignment(Qt::AlignCenter);
    link->setOpenExternalLinks(true);
    layout->addWidget(link);
    auto *buttons = new QDialogButtonBox(QDialogButtonBox::Close);
    QObject::connect(buttons, &QDialogButtonBox::rejected, dialog, &QDialog::reject);
    layout->addWidget(buttons);
    dialog->open();
}

void createMenus(QMainWindow *window) {
    QMenu *file = window->menuBar()->addMenu(QCoreApplication::translate("Menu", "&File"));
    actions.newWorkspace = addAction(file, QCoreApplication::translate("Menu", "&New workspace…"), QKeySequence::keyBindings(QKeySequence::New), []() {
        if (!confirmDiscard()) {
            return;
        }
        QString path = QFileDialog::getSaveFileName(mainWindow, QCoreApplication::translate("Menu", "New workspace"), QString(),
                                                    QCoreApplication::translate("Menu", "Workspace files (*.json)"), nullptr, fileDialogOptions);
        if (path.isEmpty()) {
            return;
        }
        if (QFileInfo(path).suffix().isEmpty()) {
            path += QStringLiteral(".json");
        }
        sendCommand({{"command", "new_workspace"}, {"path", path}});
    });
    actions.openWorkspace = addAction(file, QCoreApplication::translate("Menu", "&Open workspace…"), QKeySequence::keyBindings(QKeySequence::Open), []() {
        if (!confirmDiscard()) {
            return;
        }
        const QString path = QFileDialog::getOpenFileName(mainWindow, QCoreApplication::translate("Menu", "Open workspace"), QString(),
                                                          QCoreApplication::translate("Menu", "Workspace files (*.json);;All files (*)"), nullptr, fileDialogOptions);
        if (!path.isEmpty()) {
            sendCommand({{"command", "open_workspace"}, {"path", path}});
        }
    });
    actions.save = addAction(file, QCoreApplication::translate("Menu", "&Save"), QKeySequence::keyBindings(QKeySequence::Save),
                             []() { sendCommand({{"command", "save"}}); });
    actions.closeWorkspace = addAction(file, QCoreApplication::translate("Menu", "&Close workspace"), QKeySequence::keyBindings(QKeySequence::Close), []() {
        if (confirmDiscard()) {
            sendCommand({{"command", "close_workspace"}});
        }
    });
    file->addSeparator();
    actions.import = file->addMenu(QCoreApplication::translate("Menu", "&Import"));
    // importFrom asks for a file of the format and lets Go import it.
    const auto importFrom = [](const QString &format, const QString &filter) {
        const QString path = QFileDialog::getOpenFileName(mainWindow, QCoreApplication::translate("Menu", "Import"), QString(), filter, nullptr, fileDialogOptions);
        if (!path.isEmpty()) {
            sendCommand({{"command", "import"}, {"target", format}, {"path", path}});
        }
    };
    addAction(actions.import, QCoreApplication::translate("Menu", "&Insomnia…"), {}, [importFrom]() {
        importFrom(QStringLiteral("insomnia"), QCoreApplication::translate("Menu", "Insomnia v4 exports (*.json);;All files (*)"));
    });
    actions.importBruno = addAction(actions.import, QCoreApplication::translate("Menu", "&Bruno…"), {}, [importFrom]() {
        importFrom(QStringLiteral("bruno"), QCoreApplication::translate("Menu", "Bruno collections (*.yml *.yaml *.zip);;All files (*)"));
    });
    addAction(actions.import, QCoreApplication::translate("Menu", "&OpenAPI…"), {}, [importFrom]() {
        importFrom(QStringLiteral("openapi"), QCoreApplication::translate("Menu", "OpenAPI documents (*.json *.yaml *.yml);;All files (*)"));
    });
    file->addSeparator();
    actions.quit = addAction(file, QCoreApplication::translate("Menu", "&Quit"), QKeySequence::keyBindings(QKeySequence::Quit),
                             []() { mainWindow->close(); });
    actions.quit->setMenuRole(QAction::QuitRole);

    QMenu *edit = window->menuBar()->addMenu(QCoreApplication::translate("Menu", "&Edit"));
    addAction(edit, QCoreApplication::translate("Menu", "&Undo"), QKeySequence::keyBindings(QKeySequence::Undo), []() { invokeOnFocus("undo"); });
    addAction(edit, QCoreApplication::translate("Menu", "&Redo"), QKeySequence::keyBindings(QKeySequence::Redo), []() { invokeOnFocus("redo"); });
    edit->addSeparator();
    addAction(edit, QCoreApplication::translate("Menu", "Cu&t"), QKeySequence::keyBindings(QKeySequence::Cut), []() { invokeOnFocus("cut"); });
    addAction(edit, QCoreApplication::translate("Menu", "&Copy"), QKeySequence::keyBindings(QKeySequence::Copy), []() { invokeOnFocus("copy"); });
    addAction(edit, QCoreApplication::translate("Menu", "&Paste"), QKeySequence::keyBindings(QKeySequence::Paste), []() { invokeOnFocus("paste"); });
    edit->addSeparator();
    addAction(edit, QCoreApplication::translate("Menu", "&Find…"), QKeySequence::keyBindings(QKeySequence::Find), []() {
        views.searchField->setFocus(Qt::ShortcutFocusReason);
        views.searchField->selectAll();
    });
    addAction(edit, QCoreApplication::translate("Menu", "Find &next"), QKeySequence::keyBindings(QKeySequence::FindNext), []() { moveToMatch(false); });
    addAction(edit, QCoreApplication::translate("Menu", "Find pre&vious"), QKeySequence::keyBindings(QKeySequence::FindPrevious), []() { moveToMatch(true); });
    edit->addSeparator();
    QAction *preferences = addAction(edit, QCoreApplication::translate("Menu", "Pre&ferences…"), QKeySequence::keyBindings(QKeySequence::Preferences),
                                     []() { sendCommand({{"command", "show_preferences"}}); });
    preferences->setMenuRole(QAction::PreferencesRole);

    QMenu *workspace = window->menuBar()->addMenu(QCoreApplication::translate("Menu", "&Workspace"));
    actions.newAPI = addAction(workspace, QCoreApplication::translate("Menu", "New &API…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_A)}, []() {
        createElement("new_api", QCoreApplication::translate("Menu", "New API"), QCoreApplication::translate("Workspace", "New API"));
    });
    actions.newChain = addAction(workspace, QCoreApplication::translate("Menu", "New &chain…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_G)}, []() {
        createElement("new_chain", QCoreApplication::translate("Menu", "New chain"), QCoreApplication::translate("Workspace", "New chain"));
    });
    actions.newRequest = addAction(workspace, QCoreApplication::translate("Menu", "New &request…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_R)}, []() {
        createElement("new_request", QCoreApplication::translate("Menu", "New request"), QCoreApplication::translate("Workspace", "New request"));
    });
    actions.newVariable = addAction(workspace, QCoreApplication::translate("Menu", "New &variable…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_V)}, []() {
        const QString name = askName(QCoreApplication::translate("Menu", "New variable"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_variable"}, {"id", views.environmentAPI}, {"name", name}});
        }
    });
    actions.newEnvironment = addAction(workspace, QCoreApplication::translate("Menu", "New &environment…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_E)}, []() {
        const QString name = askName(QCoreApplication::translate("Menu", "New environment"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_environment"}, {"id", views.environmentAPI}, {"name", name}});
        }
    });
    workspace->addSeparator();
#ifdef Q_OS_MACOS
    const QList<QKeySequence> renameKeys = {QKeySequence(Qt::Key_Return)};
    const QList<QKeySequence> deleteKeys = {QKeySequence(Qt::CTRL | Qt::Key_Backspace), QKeySequence(Qt::Key_Delete)};
#else
    const QList<QKeySequence> renameKeys = {QKeySequence(Qt::Key_F2)};
    const QList<QKeySequence> deleteKeys = {QKeySequence(Qt::Key_Delete)};
#endif
    actions.rename = addAction(workspace, QCoreApplication::translate("Menu", "Re&name…"), renameKeys, []() {
        const QString name = askName(QCoreApplication::translate("Menu", "Rename"), QCoreApplication::translate("Workspace", "Name:"), selectedName());
        if (!name.isEmpty()) {
            sendCommand({{"command", "rename"}, {"id", selectedID()}, {"name", name}});
        }
    });
    actions.duplicate = addAction(workspace, QCoreApplication::translate("Menu", "&Duplicate"), {QKeySequence(Qt::CTRL | Qt::Key_D)},
                                  []() { sendCommand({{"command", "duplicate"}, {"id", selectedID()}}); });
    actions.remove = addAction(workspace, QCoreApplication::translate("Menu", "De&lete…"), deleteKeys,
                               []() { sendCommand({{"command", "delete"}, {"id", selectedID()}}); });
    // These shortcuts act on the tree only, so that they do not take keys
    // such as Delete away from text fields.
    for (QAction *action : {actions.rename, actions.duplicate, actions.remove}) {
        action->setShortcutContext(Qt::WidgetWithChildrenShortcut);
        views.workspaceTree->addAction(action);
    }

    QMenu *request = window->menuBar()->addMenu(QCoreApplication::translate("Menu", "&Request"));
    actions.send = addAction(request, QCoreApplication::translate("Menu", "&Send"), {QKeySequence(Qt::CTRL | Qt::Key_Return)}, requestSend);
    actions.cancel = addAction(request, QCoreApplication::translate("Menu", "&Cancel"), {QKeySequence(Qt::Key_Escape)},
                               []() { bridgeCancelRequested(); });
    actions.runChain = addAction(request, QCoreApplication::translate("Menu", "&Run chain"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_Return)},
                                 []() { sendCommand({{"command", "run_chain"}, {"id", selectedID()}}); });
    request->addSeparator();
    actions.saveBody = addAction(request, QCoreApplication::translate("Menu", "Save response &body…"), QKeySequence::keyBindings(QKeySequence::SaveAs),
                                 saveResponseBody);

    QMenu *help = window->menuBar()->addMenu(QCoreApplication::translate("Menu", "&Help"));
    // On macOS, the menu roles move both entries to the application menu.
    addAction(help, QCoreApplication::translate("Menu", "&About Alviss"), {}, showAbout)->setMenuRole(QAction::AboutRole);
    addAction(help, QCoreApplication::translate("Menu", "About &Qt"), {}, []() { QApplication::aboutQt(); })->setMenuRole(QAction::AboutQtRole);
    updateActions();
}

Language languageFromName(const QString &name) {
    if (name == QLatin1String("json")) {
        return Language::Json;
    }
    if (name == QLatin1String("xml")) {
        return Language::Xml;
    }
    return Language::Text;
}

// alignEnvironmentSelector indents the label of the environment selector, so
// that it starts where the text of the first menu starts. The offset depends
// on the widget style and is therefore measured.
void alignEnvironmentSelector(QMainWindow *window) {
    QMenuBar *bar = window->menuBar();
    const QList<QAction *> menus = bar->actions();
    QWidget *row = views.environmentSelector->parentWidget();
    if (menus.isEmpty() || row == nullptr) {
        return;
    }
    const QRect item = bar->actionGeometry(menus.first());
    const QString text = menus.first()->text().remove(QLatin1Char('&'));
    const int textLeft = item.left() + (item.width() - bar->fontMetrics().horizontalAdvance(text)) / 2;
    const int indent = bar->mapTo(window, QPoint(textLeft, 0)).x() - row->mapTo(window, QPoint(0, 0)).x();
    views.environmentRow->setContentsMargins(qMax(0, indent), 0, 0, 0);
}

// createResponseColumn creates the right column: the list of the last run of
// the selected chain (CHN-009), shown only for a chain, above the response
// view.
QWidget *createResponseColumn() {
    auto *column = new QWidget();
    auto *layout = new QVBoxLayout(column);
    layout->setContentsMargins(0, 0, 0, 0);
    views.runPanel = new QWidget();
    auto *panel = new QVBoxLayout(views.runPanel);
    views.runList = new QTreeWidget();
    views.runList->setHeaderLabels({QCoreApplication::translate("ChainRun", "Request"), QCoreApplication::translate("ChainRun", "State"),
                                    QCoreApplication::translate("ChainRun", "Status"), QCoreApplication::translate("ChainRun", "Duration")});
    views.runList->setRootIsDecorated(false);
    views.runList->setMaximumHeight(views.runList->fontMetrics().height() * 9);
    views.runList->setSizePolicy(QSizePolicy::Ignored, QSizePolicy::Preferred);
    panel->addWidget(views.runList);
    auto *line = new QHBoxLayout();
    views.runReason = new QLabel();
    views.runReason->setSizePolicy(QSizePolicy::Ignored, QSizePolicy::Fixed);
    QPalette palette;
    palette.setColor(QPalette::WindowText, errorColor());
    views.runReason->setPalette(palette);
    views.restartRun = new QPushButton();
    line->addWidget(views.runReason, 1);
    line->addWidget(views.restartRun);
    panel->addLayout(line);
    views.runPanel->hide();
    layout->addWidget(views.runPanel);
    layout->addWidget(createResponseView(), 1);
    QObject::connect(views.runList, &QTreeWidget::currentItemChanged, column, [](QTreeWidgetItem *current) {
        if (!views.loadingRun && current != nullptr) {
            sendCommand({{"command", "select_run_entry"}, {"position", views.runList->indexOfTopLevelItem(current)}});
        }
    });
    QObject::connect(views.restartRun, &QPushButton::clicked, column, []() { sendCommand({{"command", "restart_chain"}, {"id", views.runChain}}); });
    return column;
}

QMainWindow *createMainWindow(int width, int height) {
    auto *window = new MainWindow();
    window->setWindowTitle(QCoreApplication::translate("MainWindow", "Alviss"));
    auto *splitter = new QSplitter(Qt::Horizontal);
    views.columns = splitter;
    splitter->addWidget(new Column(createWorkspaceColumn()));
    splitter->addWidget(new Column(createEditorColumn()));
    splitter->addWidget(new Column(createResponseColumn()));
    // The workspace tree takes a quarter of the width, request and response
    // share the rest equally.
    splitter->setStretchFactor(0, 2);
    splitter->setStretchFactor(1, 3);
    splitter->setStretchFactor(2, 3);
    window->setCentralWidget(splitter);
    window->resize(width, height);
    views.editor->setEnabled(false);
    createMenus(window);
    return window;
}

}

void bridge_init(void) {
    application = new QApplication(argCount, argValues);
    // The desktop file name lets Wayland compositors find the icon of the
    // installed desktop file packaging/alviss.desktop.
    QGuiApplication::setDesktopFileName(QStringLiteral("alviss"));
    applyAppearance();
    // Where the appearance follows the system, a change of the system color
    // scheme is applied at once (PLAT-010).
    QObject::connect(QGuiApplication::styleHints(), &QStyleHints::colorSchemeChanged, application, []() {
        if (appearanceMode == QLatin1String("system")) {
            applyAppearance();
        }
    });
}

void bridge_set_appearance(const char *mode, size_t length) {
    appearanceMode = QString::fromUtf8(mode, static_cast<qsizetype>(length));
    applyAppearance();
}

// addImportedItems adds the chains and requests of an import below parent.
void addImportedItems(QTreeWidgetItem *parent, const QJsonArray &items) {
    for (const QJsonValue &value : items) {
        const QJsonObject item = value.toObject();
        auto *entry = new QTreeWidgetItem(parent);
        entry->setText(0, item[QStringLiteral("name")].toString());
        if (item[QStringLiteral("kind")].toString() == QLatin1String("chain")) {
            entry->setText(1, QCoreApplication::translate("Import", "Chain"));
            addImportedItems(entry, item[QStringLiteral("items")].toArray());
        } else {
            entry->setText(1, QCoreApplication::translate("Import", "Request %1").arg(item[QStringLiteral("method")].toString()));
        }
    }
}

// addImportedNames adds a node titled title with the names below parent and
// returns it, or nullptr if there are no names.
QTreeWidgetItem *addImportedNames(QTreeWidgetItem *parent, const QString &title, const QJsonArray &names) {
    if (names.isEmpty()) {
        return nullptr;
    }
    auto *node = new QTreeWidgetItem(parent);
    node->setText(0, title);
    for (const QJsonValue &name : names) {
        (new QTreeWidgetItem(node))->setText(0, name.toString());
    }
    return node;
}

void bridge_ask_new_workspace(const char *name, size_t length) {
    auto *dialog = new QFileDialog(mainWindow, QCoreApplication::translate("Menu", "New workspace"), QString(),
                                   QCoreApplication::translate("Menu", "Workspace files (*.json)"));
    dialog->setOptions(fileDialogOptions);
    dialog->setAcceptMode(QFileDialog::AcceptSave);
    dialog->setDefaultSuffix(QStringLiteral("json"));
    dialog->selectFile(QString::fromUtf8(name, static_cast<qsizetype>(length)));
    dialog->setAttribute(Qt::WA_DeleteOnClose);
    QObject::connect(dialog, &QFileDialog::fileSelected, dialog, [](const QString &path) {
        sendCommand({{"command", "import_workspace"}, {"path", path}});
    });
    QObject::connect(dialog, &QFileDialog::rejected, dialog, []() { sendCommand({{"command", "import_cancel"}}); });
    dialog->open();
}

void bridge_show_import_preview(const char *data, size_t length) {
    const QJsonObject preview = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    auto *dialog = new QDialog(mainWindow);
    dialog->setWindowTitle(QCoreApplication::translate("Import", "Import"));
    dialog->setAttribute(Qt::WA_DeleteOnClose);
    dialog->resize(720, 540);
    auto *layout = new QVBoxLayout(dialog);
    auto *hint = new QLabel(QCoreApplication::translate("Import", "These elements are added to the workspace. Double-click the name of an API to rename it."));
    hint->setWordWrap(true);
    layout->addWidget(hint);
    auto *tree = new QTreeWidget();
    tree->setColumnCount(2);
    tree->setHeaderLabels({QCoreApplication::translate("Import", "Element"), QCoreApplication::translate("Import", "Kind")});
    tree->setEditTriggers(QAbstractItemView::DoubleClicked | QAbstractItemView::EditKeyPressed);
    QList<QTreeWidgetItem *> apis;
    QList<QTreeWidgetItem *> variableNodes;
    for (const QJsonValue &value : preview[QStringLiteral("apis")].toArray()) {
        const QJsonObject api = value.toObject();
        auto *item = new QTreeWidgetItem(tree);
        item->setText(0, api[QStringLiteral("name")].toString());
        item->setText(1, QCoreApplication::translate("Import", "API"));
        item->setFlags(item->flags() | Qt::ItemIsEditable);
        if (api[QStringLiteral("conflict")].toBool()) {
            // XCH-005: the user renames an API whose name is empty or in use.
            item->setForeground(0, QColor(0xe0, 0x30, 0x30));
            item->setToolTip(0, QCoreApplication::translate("Import", "This name is empty or already in use. Rename the API."));
        }
        addImportedNames(item, QCoreApplication::translate("Import", "Environments"), api[QStringLiteral("environments")].toArray());
        QTreeWidgetItem *variables = addImportedNames(item, QCoreApplication::translate("Import", "Variables"), api[QStringLiteral("variables")].toArray());
        variableNodes.append(variables);
        if (variables != nullptr) {
            // XCH-009: checked variables are imported as secrets.
            variables->setText(1, QCoreApplication::translate("Import", "Check to import as secret"));
            for (int idx = 0; idx < variables->childCount(); ++idx) {
                variables->child(idx)->setFlags(variables->child(idx)->flags() | Qt::ItemIsUserCheckable);
                variables->child(idx)->setCheckState(0, Qt::Unchecked);
            }
        }
        addImportedItems(item, api[QStringLiteral("items")].toArray());
        item->setExpanded(true);
        apis.append(item);
    }
    tree->resizeColumnToContents(0);
    layout->addWidget(tree, 2);
    const QJsonArray problems = preview[QStringLiteral("problems")].toArray();
    if (!problems.isEmpty()) {
        auto *title = new QLabel(QCoreApplication::translate("Import", "These elements could not be converted:"));
        layout->addWidget(title);
        auto *list = new QTreeWidget();
        list->setColumnCount(2);
        list->setRootIsDecorated(false);
        list->setHeaderLabels({QCoreApplication::translate("Import", "Element"), QCoreApplication::translate("Import", "Reason")});
        for (const QJsonValue &value : problems) {
            const QJsonObject problem = value.toObject();
            new QTreeWidgetItem(list, {problem[QStringLiteral("element")].toString(), problem[QStringLiteral("reason")].toString()});
        }
        list->resizeColumnToContents(0);
        layout->addWidget(list, 1);
    }
    auto *buttons = new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel);
    buttons->button(QDialogButtonBox::Ok)->setText(QCoreApplication::translate("Import", "Import"));
    layout->addWidget(buttons);
    QObject::connect(buttons, &QDialogButtonBox::accepted, dialog, [dialog, apis, variableNodes]() {
        QJsonArray names;
        QJsonArray secrets;
        for (int api = 0; api < apis.size(); ++api) {
            names.append(apis[api]->text(0).trimmed());
            const QTreeWidgetItem *variables = variableNodes[api];
            for (int idx = 0; variables != nullptr && idx < variables->childCount(); ++idx) {
                if (variables->child(idx)->checkState(0) == Qt::Checked) {
                    secrets.append(QJsonObject{{"api", api}, {"name", variables->child(idx)->text(0)}});
                }
            }
        }
        dialog->accept();
        sendCommand({{"command", "import_accept"}, {"state", QJsonObject{{"names", names}, {"secrets", secrets}}}});
    });
    QObject::connect(buttons, &QDialogButtonBox::rejected, dialog, &QDialog::reject);
    // Closing the window or pressing Escape rejects the dialog as well.
    QObject::connect(dialog, &QDialog::rejected, dialog, []() { sendCommand({{"command", "import_cancel"}}); });
    dialog->open();
}

void bridge_show_preferences(const char *data, size_t length) {
    const QJsonObject settings = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    auto *dialog = new QDialog(mainWindow);
    dialog->setWindowTitle(QCoreApplication::translate("Preferences", "Preferences"));
    dialog->setAttribute(Qt::WA_DeleteOnClose);
    auto *layout = new QVBoxLayout(dialog);
    auto *form = new QFormLayout();
    auto *appearance = new QComboBox();
    appearance->addItem(QCoreApplication::translate("Preferences", "Dark"), QStringLiteral("dark"));
    appearance->addItem(QCoreApplication::translate("Preferences", "Light"), QStringLiteral("light"));
    appearance->addItem(QCoreApplication::translate("Preferences", "System"), QStringLiteral("system"));
    appearance->setCurrentIndex(qMax(0, appearance->findData(settings[QStringLiteral("appearance")].toString())));
    form->addRow(QCoreApplication::translate("Preferences", "Appearance:"), appearance);
    auto *store = new QComboBox();
    store->addItem(QCoreApplication::translate("Preferences", "Secret store of the system"), QStringLiteral("system"));
    store->addItem(QCoreApplication::translate("Preferences", "Vault next to the workspace file"), QStringLiteral("vault"));
    store->setCurrentIndex(qMax(0, store->findData(settings[QStringLiteral("secret_store")].toString())));
    form->addRow(QCoreApplication::translate("Preferences", "Secret values:"), store);
    auto *limit = new QSpinBox();
    limit->setRange(1, 1024);
    limit->setSuffix(QCoreApplication::translate("Preferences", " MiB"));
    limit->setValue(settings[QStringLiteral("display_limit_mib")].toInt());
    limit->setToolTip(QCoreApplication::translate("Preferences", "Longer bodies are shown shortened unless View all is enabled."));
    form->addRow(QCoreApplication::translate("Preferences", "Shorten bodies above:"), limit);
    // A plain input field for whole MiB from 1 to 1024 (RSP-003).
    auto *highlight = new QLineEdit(QString::number(settings[QStringLiteral("highlight_limit_mib")].toInt()));
    highlight->setObjectName(QStringLiteral("highlight_limit"));
    highlight->setValidator(new QIntValidator(1, 1024, highlight));
    highlight->setMaximumWidth(highlight->fontMetrics().averageCharWidth() * 8);
    highlight->setToolTip(QCoreApplication::translate("Preferences", "Larger bodies are shown without colors, so that slower computers stay responsive. 1 to 1024 MiB."));
    auto *highlightLine = new QHBoxLayout();
    highlightLine->addWidget(highlight);
    highlightLine->addWidget(new QLabel(QCoreApplication::translate("Preferences", "MiB")));
    highlightLine->addStretch();
    form->addRow(QCoreApplication::translate("Preferences", "Highlight bodies up to:"), highlightLine);
    auto *splashScreen = new QCheckBox(QCoreApplication::translate("Preferences", "Show the splash screen at start"));
    splashScreen->setChecked(settings[QStringLiteral("show_splash")].toBool());
    form->addRow(QString(), splashScreen);
    // The log level decides what the log file alviss.log in the state
    // directory records of each request (PRIV-003).
    const QString infoText = QCoreApplication::translate("Preferences", "Logs API, request and chain, no content.");
    const QString debugText = QCoreApplication::translate("Preferences", "Logs API, request, response and chain including content, secrets masked.");
    auto *logLevel = new QComboBox();
    logLevel->setObjectName(QStringLiteral("log_level"));
    logLevel->addItem(QCoreApplication::translate("Preferences", "Info"), QStringLiteral("info"));
    logLevel->setItemData(0, infoText, Qt::ToolTipRole);
    logLevel->addItem(QCoreApplication::translate("Preferences", "Debug"), QStringLiteral("debug"));
    logLevel->setItemData(1, debugText, Qt::ToolTipRole);
    logLevel->setCurrentIndex(qMax(0, logLevel->findData(settings[QStringLiteral("log_level")].toString())));
    auto *logDescription = new QLabel();
    logDescription->setObjectName(QStringLiteral("log_level_description"));
    const auto describeLevel = [logLevel, logDescription]() {
        logDescription->setText(logLevel->currentData(Qt::ToolTipRole).toString());
        logLevel->setToolTip(logDescription->text());
    };
    describeLevel();
    QObject::connect(logLevel, QOverload<int>::of(&QComboBox::currentIndexChanged), dialog, describeLevel);
    form->addRow(QCoreApplication::translate("Preferences", "Log level:"), logLevel);
    form->addRow(QString(), logDescription);
    auto *lock = new QSpinBox();
    lock->setRange(1, 24 * 60);
    lock->setSuffix(QCoreApplication::translate("Preferences", " min"));
    lock->setValue(settings[QStringLiteral("vault_lock_minutes")].toInt());
    form->addRow(QCoreApplication::translate("Preferences", "Lock the vault after:"), lock);
    layout->addLayout(form);
    auto *buttons = new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel);
    layout->addWidget(buttons);
    dialog->setMinimumWidth(dialog->fontMetrics().averageCharWidth() * 80);
    // OK is enabled only for a valid size.
    QObject::connect(highlight, &QLineEdit::textChanged, dialog, [buttons, highlight]() {
        buttons->button(QDialogButtonBox::Ok)->setEnabled(highlight->hasAcceptableInput());
    });
    QObject::connect(buttons, &QDialogButtonBox::accepted, dialog, [dialog, appearance, store, lock, limit, splashScreen, logLevel, highlight]() {
        QJsonObject state;
        state[QStringLiteral("appearance")] = appearance->currentData().toString();
        state[QStringLiteral("secret_store")] = store->currentData().toString();
        state[QStringLiteral("vault_lock_minutes")] = lock->value();
        state[QStringLiteral("display_limit_mib")] = limit->value();
        state[QStringLiteral("show_splash")] = splashScreen->isChecked();
        state[QStringLiteral("log_level")] = logLevel->currentData().toString();
        state[QStringLiteral("highlight_limit_mib")] = highlight->text().toInt();
        sendCommand({{"command", "preferences"}, {"state", state}});
        dialog->accept();
    });
    QObject::connect(buttons, &QDialogButtonBox::rejected, dialog, &QDialog::reject);
    dialog->open();
}

void bridge_set_highlight_limit(int64_t limit) {
    highlightLimit = limit;
    if (views.requestBody != nullptr) {
        updateBodyLanguage();
    }
}

void bridge_set_window_icon(const char *data, size_t length) {
    QPixmap pixmap;
    if (pixmap.loadFromData(reinterpret_cast<const uchar *>(data), static_cast<uint>(length))) {
        QApplication::setWindowIcon(QIcon(pixmap));
    }
}

void bridge_show_main_window(const char *geometry, size_t geometry_length,
                             const char *splitter_state, size_t splitter_state_length) {
    mainWindow = createMainWindow(1280, 1024);
    if (geometry_length > 0) {
        mainWindow->restoreGeometry(QByteArray(geometry, static_cast<qsizetype>(geometry_length)));
    }
    if (splitter_state_length > 0) {
        views.columns->restoreState(QByteArray(splitter_state, static_cast<qsizetype>(splitter_state_length)));
    }
    mainWindow->show();
    QTimer::singleShot(0, mainWindow, []() { alignEnvironmentSelector(mainWindow); });
}

void bridge_set_about(const char *version, size_t version_length, const char *image, size_t image_length) {
    aboutVersion = QString::fromUtf8(version, static_cast<qsizetype>(version_length));
    aboutImage = QByteArray(image, static_cast<qsizetype>(image_length));
}

void bridge_show_splash(const char *image, size_t length) {
    if (splash != nullptr) {
        splash->close();
    }
    auto *overlay = new SplashOverlay(QByteArray(image, static_cast<qsizetype>(length)), mainWindow);
    splash = overlay;
    overlay->show();
    splashShown.start();
    // The main window is ready once the event loop has run; the splash screen
    // stays for at least 1.5 seconds (PLAT-011).
    QTimer::singleShot(0, overlay, [overlay]() {
        QTimer::singleShot(qMax<qint64>(0, 1500 - splashShown.elapsed()), overlay, [overlay]() { overlay->close(); });
    });
}

int bridge_splash_visible(void) {
    return splash != nullptr && splash->isVisible();
}

void bridge_splash_click(void) {
    if (splash != nullptr) {
        QMouseEvent press(QEvent::MouseButtonPress, QPointF(10, 10), QPointF(10, 10), Qt::LeftButton, Qt::LeftButton, Qt::NoModifier);
        QCoreApplication::sendEvent(splash.data(), &press);
    }
}

void bridge_splash_geometry(int width, int height, int *geometry) {
    const QSize original = mainWindow->size();
    mainWindow->resize(width, height);
    QCoreApplication::processEvents();
    const QRect area = splash != nullptr ? splash->geometry() : QRect();
    const int values[] = {mainWindow->width(), mainWindow->height(), area.x(), area.y(), area.width(), area.height()};
    std::copy(std::begin(values), std::end(values), geometry);
    mainWindow->resize(original);
    QCoreApplication::processEvents();
}

void bridge_measure_main_window(int width, int height, int *sizes, int *minimums, int count) {
    QGuiApplication::setQuitOnLastWindowClosed(false);
    QMainWindow *window = createMainWindow(width, height);
    window->show();
    for (int pass = 0; pass < 3; ++pass) {
        QCoreApplication::processEvents();
    }
    auto *splitter = static_cast<QSplitter *>(window->centralWidget());
    const QList<int> current = splitter->sizes();
    for (int idx = 0; idx < count; ++idx) {
        sizes[idx] = idx < current.size() ? current[idx] : 0;
        QWidget *column = idx < splitter->count() ? splitter->widget(idx) : nullptr;
        minimums[idx] = column != nullptr ? qMax(column->minimumWidth(), column->minimumSizeHint().width()) : 0;
    }
    window->hide();
    delete window;
}

int bridge_exec(void) {
    return application->exec();
}

void bridge_quit(int exit_code) {
    application->exit(exit_code);
}

int bridge_on_ui_thread(void) {
    return QThread::currentThread() == application->thread();
}

void bridge_dispatch(uintptr_t handle) {
    QMetaObject::invokeMethod(
        application, [handle]() { bridgeRunTask(handle); }, Qt::QueuedConnection);
}

void bridge_set_sending(int sending) {
    views.sending = sending != 0;
    views.send->setEnabled(!sending);
    views.cancel->setEnabled(sending);
    updateActions();
    if (sending) {
        views.status->setText(QCoreApplication::translate("ResponseView", "Sending…"));
        views.duration->clear();
        views.size->clear();
        views.sendingOverlay->start();
    } else {
        views.sendingOverlay->stop();
    }
}

int bridge_sending_overlay(char *text, size_t size, int *waiting, int *counting) {
    const QByteArray elapsed = views.sendingOverlay->elapsedText().toUtf8();
    const size_t length = qMin(size - 1, static_cast<size_t>(elapsed.size()));
    std::memcpy(text, elapsed.constData(), length);
    text[length] = '\0';
    *waiting = views.sendingOverlay->waiting();
    *counting = views.sendingOverlay->counting();
    return views.sendingOverlay->isVisible() && views.sendingOverlay->geometry() == views.sendingOverlay->parentWidget()->rect();
}

void bridge_leave_base_url(int reason) {
    QFocusEvent entered(QEvent::FocusIn, Qt::OtherFocusReason);
    QCoreApplication::sendEvent(views.environmentBaseURL, &entered);
    const Qt::FocusReason reasons[] = {Qt::TabFocusReason, Qt::PopupFocusReason, Qt::ActiveWindowFocusReason};
    QFocusEvent left(QEvent::FocusOut, reasons[reason]);
    QCoreApplication::sendEvent(views.environmentBaseURL, &left);
}

void bridge_confirm_base_url(void) {
    QKeyEvent press(QEvent::KeyPress, Qt::Key_Return, Qt::NoModifier, QStringLiteral("\r"));
    QCoreApplication::sendEvent(views.environmentBaseURL, &press);
}

int bridge_base_url_field(char *text, size_t size, char *problem, size_t problem_size) {
    const auto copy = [](const QString &value, char *target, size_t capacity) {
        const QByteArray data = value.toUtf8();
        const size_t length = qMin(capacity - 1, static_cast<size_t>(data.size()));
        std::memcpy(target, data.constData(), length);
        target[length] = '\0';
    };
    copy(views.environmentBaseURL->text(), text, size);
    copy(views.environmentBaseURLProblem->isHidden() ? QString() : views.environmentBaseURLProblem->text(), problem, problem_size);
    return fieldMarked(views.environmentBaseURL);
}

// copyText copies value into target, at most capacity bytes including the
// terminating NUL.
static void copyText(const QString &value, char *target, size_t capacity) {
    const QByteArray data = value.toUtf8();
    const size_t length = qMin(capacity - 1, static_cast<size_t>(data.size()));
    std::memcpy(target, data.constData(), length);
    target[length] = '\0';
}

int bridge_status_lines(char *text, size_t size) {
    const QStringList lines = views.status->shownLines();
    copyText(lines.join(QLatin1Char('\n')), text, size);
    return static_cast<int>(lines.size());
}

int bridge_click_status(char *text, size_t size) {
    QMouseEvent press(QEvent::MouseButtonPress, QPointF(1, 1), views.status->mapToGlobal(QPointF(1, 1)), Qt::LeftButton, Qt::LeftButton, Qt::NoModifier);
    QMouseEvent release(QEvent::MouseButtonRelease, QPointF(1, 1), views.status->mapToGlobal(QPointF(1, 1)), Qt::LeftButton, Qt::NoButton, Qt::NoModifier);
    QCoreApplication::sendEvent(views.status, &press);
    QCoreApplication::sendEvent(views.status, &release);
    QDialog *popup = views.status->messagePopup();
    if (popup == nullptr || !popup->isVisible()) {
        copyText(QString(), text, size);
        return 0;
    }
    auto *edit = popup->findChild<QPlainTextEdit *>();
    copyText(edit->toPlainText(), text, size);
    const bool selectable = edit->isReadOnly() && (edit->textInteractionFlags() & Qt::TextSelectableByMouse);
    popup->close();
    return selectable ? 1 : 2;
}

int bridge_chain_steps(char *text, size_t size) {
    QStringList steps;
    for (int row = 0; row < views.chainSteps->count(); ++row) {
        steps.append(views.chainSteps->item(row)->text());
    }
    copyText(steps.join(QLatin1Char('\n')), text, size);
    return views.chainSteps->count();
}

void bridge_select_chain_step(int row) {
    views.chainSteps->setCurrentRow(row);
}

int bridge_click_chain_button(int button) {
    QPushButton *buttons[] = {views.addAction, views.editAction, views.deleteAction};
    if (!buttons[button]->isEnabled()) {
        return 0;
    }
    buttons[button]->click();
    return 1;
}

void bridge_fill_action_dialog(const char *data, size_t length) {
    const QJsonObject state = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    for (const QString &key : state.keys()) {
        if (auto *combo = views.actionDialog->findChild<QComboBox *>(key)) {
            const int index = combo->findData(state[key].toString());
            combo->setCurrentIndex(index >= 0 ? index : state[key].toInt());
        } else if (auto *edit = views.actionDialog->findChild<QLineEdit *>(key)) {
            edit->setText(state[key].toString());
        }
    }
}

int bridge_action_dialog(char *problem, size_t size, int accept) {
    if (views.actionDialog == nullptr || !views.actionDialog->isVisible()) {
        copyText(QString(), problem, size);
        return 0;
    }
    if (accept) {
        views.actionDialog->findChild<QDialogButtonBox *>()->button(QDialogButtonBox::Ok)->click();
        if (views.actionDialog == nullptr || !views.actionDialog->isVisible()) {
            copyText(QString(), problem, size);
            return 0;
        }
    }
    copyText(views.actionProblem->isHidden() ? QString() : views.actionProblem->text(), problem, size);
    return 1;
}

int bridge_chain_run_state(char *text, size_t size) {
    QStringList lines;
    for (int row = 0; row < views.runList->topLevelItemCount(); ++row) {
        const QTreeWidgetItem *item = views.runList->topLevelItem(row);
        QStringList columns;
        for (int column = 0; column < 4; ++column) {
            columns.append(item->text(column));
        }
        lines.append(columns.join(QStringLiteral(" | ")) + (item == views.runList->currentItem() ? QStringLiteral(" *") : QString()));
    }
    lines.append(QStringLiteral("reason: ") + views.runReason->text());
    lines.append(QStringLiteral("restart: ") + (views.restartRun->isHidden() ? QString() : views.restartRun->text()));
    copyText(lines.join(QLatin1Char('\n')), text, size);
    return !views.runPanel->isHidden();
}

void bridge_click_run(int target) {
    switch (target) {
    case 0:
        views.runChainButton->click();
        break;
    case 1:
        views.restartRun->click();
        break;
    default:
        actions.runChain->trigger();
    }
}

void bridge_select_run_row(int row) {
    views.runList->setCurrentItem(views.runList->topLevelItem(row));
}

int bridge_run_chain_enabled(void) {
    return actions.runChain->isEnabled();
}

// menuEntry builds menu, returns whether its last entry is enabled and
// triggers that entry if trigger is set.
static int menuEntry(QMenu *menu, int trigger) {
    QAction *entry = menu->actions().last();
    const bool enabled = entry->isEnabled();
    if (trigger && enabled) {
        entry->trigger();
    }
    delete menu;
    return enabled;
}

int bridge_response_menu(int line, int column, int trigger) {
    QTextCursor cursor(views.responseView->document()->findBlockByNumber(line));
    cursor.movePosition(QTextCursor::Right, QTextCursor::MoveAnchor, column);
    return menuEntry(views.responseView->contextMenu(views.responseView->cursorRect(cursor).center()), trigger);
}

int bridge_body_menu(int position, int trigger) {
    QTextCursor cursor(views.requestBody->document());
    cursor.setPosition(position);
    return menuEntry(views.requestBody->contextMenu(views.requestBody->cursorRect(cursor).center()), trigger);
}

void bridge_status_message(char *text, size_t size) {
    copyText(mainWindow->statusBar()->currentMessage(), text, size);
}

int bridge_request_editable(char *title, size_t size) {
    copyText(views.editorTitle->text(), title, size);
    int state = 0;
    state |= views.method->isEnabled() ? 1 : 0;
    state |= views.url->isReadOnly() ? 0 : 2;
    state |= views.requestBody->isReadOnly() ? 0 : 4;
    state |= views.requestTabs->widget(0)->isEnabled() ? 8 : 0;
    state |= views.send->isEnabled() ? 16 : 0;
    return state;
}

int bridge_workspace_actions(void) {
    return (actions.rename->isEnabled() ? 1 : 0) | (actions.duplicate->isEnabled() ? 2 : 0) | (actions.remove->isEnabled() ? 4 : 0);
}

void bridge_emit_editor_states(void) {
    apiChanged();
    environmentChanged();
}

void bridge_click_clear_cookies(void) {
    views.clearCookies->click();
}

int bridge_insecure_shown(void) {
    return !views.insecureIndicator->isHidden();
}

int bridge_preferences_log_level(int index, char *description, size_t size, int accept) {
    for (QDialog *dialog : mainWindow->findChildren<QDialog *>()) {
        auto *level = dialog->findChild<QComboBox *>(QStringLiteral("log_level"));
        if (level == nullptr || !dialog->isVisible()) {
            continue;
        }
        const int current = level->currentIndex();
        if (index >= 0) {
            level->setCurrentIndex(index);
        }
        copyText(dialog->findChild<QLabel *>(QStringLiteral("log_level_description"))->text(), description, size);
        if (accept) {
            dialog->findChild<QDialogButtonBox *>()->button(QDialogButtonBox::Ok)->click();
        }
        return current;
    }
    copyText(QString(), description, size);
    return -1;
}

int bridge_enter_highlight_limit(const char *text, size_t length) {
    for (QDialog *dialog : mainWindow->findChildren<QDialog *>()) {
        auto *field = dialog->findChild<QLineEdit *>(QStringLiteral("highlight_limit"));
        if (field != nullptr && dialog->isVisible()) {
            field->setText(QString::fromUtf8(text, static_cast<qsizetype>(length)));
            return dialog->findChild<QDialogButtonBox *>()->button(QDialogButtonBox::Ok)->isEnabled();
        }
    }
    return 0;
}

int bridge_request_body_color(int position, unsigned int *color) {
    const QTextBlock block = views.requestBody->document()->findBlock(position);
    const int offset = position - block.position();
    for (const QTextLayout::FormatRange &range : block.layout()->formats()) {
        if (offset >= range.start && offset < range.start + range.length && range.format.hasProperty(QTextFormat::ForegroundBrush)) {
            *color = range.format.foreground().color().rgb() & 0xFFFFFF;
            return 1;
        }
    }
    *color = 0;
    return 0;
}

void bridge_select_body_type(const char *type, size_t length) {
    views.bodyType->setCurrentIndex(views.bodyType->findData(QString::fromUtf8(type, static_cast<qsizetype>(length))));
}

int bridge_view_all_checked(void) {
    return views.viewAll->isChecked();
}

char *bridge_response_state(size_t *length) {
    const QJsonObject state = views.responseView->state();
    const QByteArray data = state.isEmpty() ? QByteArray() : QJsonDocument(state).toJson(QJsonDocument::Compact);
    *length = static_cast<size_t>(data.size());
    auto *result = static_cast<char *>(std::malloc(data.size() + 1));
    std::memcpy(result, data.constData(), static_cast<size_t>(data.size()));
    result[data.size()] = '\0';
    return result;
}

int bridge_response_highlighted(void) {
    return views.responseView->highlighted();
}

void bridge_click_warn_before_execute(void) {
    views.warnBeforeExecute->click();
}

void bridge_close_action_dialog(void) {
    if (views.actionDialog != nullptr) {
        views.actionDialog->reject();
    }
}

void bridge_column_widths(int width, int height, int *sizes, int count) {
    if (mainWindow->size() != QSize(width, height)) {
        mainWindow->resize(width, height);
    }
    for (int pass = 0; pass < 3; ++pass) {
        QCoreApplication::processEvents();
    }
    const QList<int> current = views.columns->sizes();
    for (int idx = 0; idx < count; ++idx) {
        sizes[idx] = idx < current.size() ? current[idx] : 0;
    }
}

int bridge_environment_list_height(void) {
    QCoreApplication::processEvents();
    views.environmentList->window()->layout()->activate();
    QCoreApplication::processEvents();
    return views.environmentList->height();
}

int bridge_composed_url_marked(void) {
    return fieldMarked(views.composedURL) && views.composedURL->toolTip() != composedURLToolTip();
}

void bridge_sending_overlay_expire(void) {
    views.sendingOverlay->expire();
}

void bridge_sending_overlay_show_elapsed(int64_t milliseconds) {
    views.sendingOverlay->showElapsed(milliseconds);
}

void bridge_sending_overlay_cancel(void) {
    views.sendingOverlay->clickCancel();
}

void bridge_show_response(const char *view, size_t view_length, uintptr_t source, const char *restore, size_t restore_length) {
    const QJsonObject response = QJsonDocument::fromJson(QByteArray(view, static_cast<qsizetype>(view_length))).object();
    const QJsonObject restored = QJsonDocument::fromJson(QByteArray(restore, static_cast<qsizetype>(restore_length))).object();
    const QString state = response[QStringLiteral("state")].toString();
    const QJsonObject metrics = response[QStringLiteral("metrics")].toObject();

    views.duration->clear();
    views.size->clear();
    views.received->clear();
    const QDateTime received = QDateTime::fromString(response[QStringLiteral("received_at")].toString(), Qt::ISODate);
    if (received.isValid()) {
        const QDateTime local = received.toLocalTime();
        views.received->setText(QCoreApplication::translate("ResponseView", "Received %1 at %2")
                                    .arg(QLocale().toString(local.date(), QLocale::ShortFormat), local.time().toString(QStringLiteral("HH:mm:ss"))));
    }
    if (state == QLatin1String("none")) {
        views.status->clear();
    } else if (state == QLatin1String("ok")) {
        views.status->setText(QCoreApplication::translate("ResponseView", "%1 %2")
                                  .arg(response[QStringLiteral("status")].toInt())
                                  .arg(response[QStringLiteral("reason")].toString()));
        views.duration->setText(formatDuration(metrics[QStringLiteral("total_us")].toInteger()));
        views.size->setText(formatSize(metrics[QStringLiteral("response_body_decoded_bytes")].toInteger()));
    } else if (state == QLatin1String("cancelled")) {
        views.status->setText(QCoreApplication::translate("ResponseView", "Request cancelled"));
    } else {
        views.status->setText(QCoreApplication::translate("ResponseView", "Error: %1").arg(response[QStringLiteral("error")].toString()), true);
    }

    const QString notice = response[QStringLiteral("notice")].toString();
    views.notice->setText(notice);
    views.notice->setVisible(!notice.isEmpty());

    // A new response is shown with view all disabled (RSP-025) and all fold
    // regions expanded (RSP-031), a response shown before as the user left
    // it (RSP-032).
    const bool truncated = response[QStringLiteral("truncated")].toBool();
    const bool all = truncated && restored[QStringLiteral("all")].toBool();
    {
        const QSignalBlocker blocker(views.viewAll);
        views.viewAll->setChecked(all);
    }
    views.viewAll->setVisible(truncated);
    views.paths = response[QStringLiteral("paths")].toBool();
    views.pathTimer->stop();
    views.responsePath->clear();
    views.responsePath->setVisible(views.paths);
    views.hasBody = response[QStringLiteral("has_body")].toBool();
    views.saveBody->setEnabled(views.hasBody);
    const bool binary = response[QStringLiteral("binary")].toBool();
    views.binaryBody->setText(QCoreApplication::translate("ResponseView", "The body is not text: %1, %2. Save it to look at it.")
                                  .arg(response[QStringLiteral("media_type")].toString(), formatSize(response[QStringLiteral("body_size")].toInteger())));
    views.binaryBody->setVisible(binary);
    views.responseView->setVisible(!binary);
    views.responseView->show(source, languageFromName(response[QStringLiteral("language")].toString()), all, restored);
    startSearch();
    updateActions();

    QList<QStringList> headerRows;
    for (const QJsonValue &header : response[QStringLiteral("headers")].toArray()) {
        const QJsonObject entry = header.toObject();
        headerRows.append({entry[QStringLiteral("name")].toString(), entry[QStringLiteral("value")].toString()});
    }
    setRows(views.responseHeaders, headerRows);
    setRows(views.metrics, state == QLatin1String("ok") ? allMetricRows(metrics) : QList<QStringList>());
    views.effectiveRequest->setPlainText(response[QStringLiteral("effective_request")].toString());
}

void bridge_set_workspace(const char *data, size_t length) {
    const QJsonObject snapshot = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    QJsonArray expanded = snapshot[QStringLiteral("expanded")].toArray();
    if (!snapshot[QStringLiteral("reset_expansion")].toBool()) {
        expanded = expandedNodes();
    }
    rebuildingTree = true;
    views.workspaceModel->clear();
    addNodes(views.workspaceModel->invisibleRootItem(), snapshot[QStringLiteral("nodes")].toArray());
    for (const QJsonValue &id : expanded) {
        if (const QModelIndex index = findNode(id.toString()); index.isValid()) {
            views.workspaceTree->expand(index);
        }
    }
    if (const QModelIndex selected = findNode(snapshot[QStringLiteral("selected")].toString()); selected.isValid()) {
        views.workspaceTree->setCurrentIndex(selected);
    }
    rebuildingTree = false;

    views.workspaceOpen = snapshot[QStringLiteral("open")].toBool();
    views.workspaceReadOnly = snapshot[QStringLiteral("read_only")].toBool();
    views.workspaceModified = snapshot[QStringLiteral("modified")].toBool();
    views.workspaceTitle = snapshot[QStringLiteral("title")].toString();
    QString title = QCoreApplication::translate("MainWindow", "Alviss");
    if (views.workspaceOpen) {
        title = views.workspaceReadOnly
                    ? QCoreApplication::translate("MainWindow", "%1 (read-only) – Alviss").arg(views.workspaceTitle)
                    : QCoreApplication::translate("MainWindow", "%1 – Alviss").arg(views.workspaceTitle);
    }
    mainWindow->setWindowTitle(title);
    mainWindow->setWindowModified(views.workspaceModified);
    updateActions();
}

void setRequestReadOnly(bool readOnly);

void bridge_show_request(const char *data, size_t length) {
    const QJsonObject request = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    const QJsonObject body = request[QStringLiteral("body")].toObject();
    views.loadingRequest = true;
    views.requestLoaded = !request[QStringLiteral("id")].toString().isEmpty();
    views.editors->setCurrentIndex(requestPage);
    views.editor->setEnabled(views.requestLoaded);
    views.method->setEditText(request[QStringLiteral("method")].toString());
    views.warnBeforeExecute->setChecked(request[QStringLiteral("warn_before_execute")].toBool());
    views.url->setText(request[QStringLiteral("url")].toString());
    showComposedURL(request[QStringLiteral("composed_url")].toString(), request[QStringLiteral("composed_incomplete")].toBool());
    setEditorRows(views.query, request[QStringLiteral("query")].toArray());
    setEditorRows(views.headers, request[QStringLiteral("headers")].toArray());
    setInheritedRows(views.requestInherited, request[QStringLiteral("inherited")].toArray());
    const int type = views.bodyType->findData(body[QStringLiteral("type")].toString());
    views.bodyType->setCurrentIndex(type >= 0 ? type : 0);
    views.bodyPages->setCurrentIndex(bodyPage(views.bodyType->currentData().toString()));
    views.requestBody->setText(body[QStringLiteral("text")].toString());
    setEditorRows(views.formFields, body[QStringLiteral("fields")].toArray());
    views.parts->setRowCount(0);
    for (const QJsonValue &value : body[QStringLiteral("parts")].toArray()) {
        const QJsonObject part = value.toObject();
        addPartRow(part[QStringLiteral("name")].toString(), part[QStringLiteral("kind")].toString(), part[QStringLiteral("value")].toString(),
                   part[QStringLiteral("content_type")].toString(), part[QStringLiteral("enabled")].toBool());
    }
    views.binaryPath->setText(body[QStringLiteral("path")].toString());
    views.requestAuth->setState(request[QStringLiteral("auth")].toObject());
    views.loadingRequest = false;
    const QString chain = request[QStringLiteral("chain")].toString();
    setRequestReadOnly(!chain.isEmpty());
    QString title = request[QStringLiteral("name")].toString();
    if (!chain.isEmpty()) {
        title = QCoreApplication::translate("RequestEditor", "%1 in %2 (read-only)").arg(title, chain);
    }
    const QByteArray name = title.toUtf8();
    bridge_set_editor_title(name.constData(), static_cast<size_t>(name.size()), request[QStringLiteral("modified")].toBool());
    updateActions();
}

// setRequestReadOnly makes the request editor read-only for a request shown
// below a chain, which is changed only in its API, while it can still be
// sent (CHN-015). The body stays selectable for Use as action target.
void setRequestReadOnly(bool readOnly) {
    views.requestReadOnly = readOnly;
    views.method->setEnabled(!readOnly);
    views.url->setReadOnly(readOnly);
    views.warnBeforeExecute->setEnabled(!readOnly);
    for (int idx = 0; idx < views.requestTabs->count(); ++idx) {
        QWidget *page = views.requestTabs->widget(idx);
        page->setEnabled(!readOnly || page->isAncestorOf(views.requestBody));
    }
    views.bodyType->setEnabled(!readOnly);
    for (int idx = 0; idx < views.bodyPages->count(); ++idx) {
        QWidget *page = views.bodyPages->widget(idx);
        page->setEnabled(!readOnly || page == views.requestBody);
    }
    views.requestBody->setReadOnly(readOnly);
}

void bridge_set_composed_url(const char *address, size_t length, int complete) {
    showComposedURL(QString::fromUtf8(address, static_cast<qsizetype>(length)), complete == 0);
}

void bridge_show_api(const char *data, size_t length) {
    const QJsonObject api = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    const QString id = api[QStringLiteral("id")].toString();
    const QString shownEnvironment = id == views.apiID ? views.apiEnvironmentID : QString();
    views.loadingAPI = true;
    views.requestLoaded = false;
    views.apiID = id;
    views.apiEnvironments = api[QStringLiteral("environments")].toArray();
    views.environmentList->clear();
    int current = 0;
    for (qsizetype idx = 0; idx < views.apiEnvironments.size(); ++idx) {
        const QJsonObject environment = views.apiEnvironments.at(idx).toObject();
        views.environmentList->addItem(listItem(environmentText(environment), environment[QStringLiteral("id")].toString()));
        if (environment[QStringLiteral("id")].toString() == shownEnvironment) {
            current = static_cast<int>(idx);
        }
    }
    views.variableList->clear();
    for (const QJsonValue &value : api[QStringLiteral("variables")].toArray()) {
        const QJsonObject variable = value.toObject();
        views.variableList->addItem(listItem(variable[QStringLiteral("name")].toString(), variable[QStringLiteral("id")].toString()));
    }
    views.apiSecrets = api[QStringLiteral("secrets")].toArray();
    views.secretsAvailable = api[QStringLiteral("secrets_available")].toBool();
    views.secretStates = QJsonObject();
    views.secretList->clear();
    for (const QJsonValue &value : views.apiSecrets) {
        const QJsonObject declaration = value.toObject();
        views.secretList->addItem(listItem(declaration[QStringLiteral("name")].toString(), declaration[QStringLiteral("id")].toString()));
    }
    setEditorRows(views.apiHeaders, api[QStringLiteral("headers")].toArray());
    views.apiAuth->setState(api[QStringLiteral("auth")].toObject());
    const QJsonObject settings = api[QStringLiteral("settings")].toObject();
    views.apiTimeout->setValue(settings[QStringLiteral("timeout_ms")].toInt());
    views.apiFollowRedirects->setChecked(settings[QStringLiteral("follow_redirects")].toBool());
    views.apiMaxRedirects->setValue(settings[QStringLiteral("max_redirects")].toInt());
    views.apiCookies->setChecked(settings[QStringLiteral("cookies")].toBool());
    views.apiProxy->setText(settings[QStringLiteral("proxy")].toString());
    views.loadingAPI = false;
    views.environmentList->setCurrentRow(current);
    loadEnvironment(current);
    views.editors->setCurrentIndex(apiPage);
    const QByteArray name = api[QStringLiteral("name")].toString().toUtf8();
    bridge_set_editor_title(name.constData(), static_cast<size_t>(name.size()), api[QStringLiteral("modified")].toBool());
    updateActions();
}

void bridge_show_chain(const char *data, size_t length) {
    const QJsonObject group = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    views.loadingChain = true;
    views.requestLoaded = false;
    views.chainID = group[QStringLiteral("id")].toString();
    views.chainRequests = group[QStringLiteral("requests")].toArray();
    views.chainActions = group[QStringLiteral("actions")].toArray();
    showChainSteps();
    views.editAction->setEnabled(!selectedAction().isEmpty());
    views.deleteAction->setEnabled(!selectedAction().isEmpty());
    views.loadingChain = false;
    views.editors->setCurrentIndex(chainPage);
    const QByteArray name = group[QStringLiteral("name")].toString().toUtf8();
    bridge_set_editor_title(name.constData(), static_cast<size_t>(name.size()), group[QStringLiteral("modified")].toBool());
    updateActions();
}

void bridge_set_chain_run(const char *data, size_t length) {
    const QJsonObject run = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    const QJsonArray entries = run[QStringLiteral("entries")].toArray();
    views.runPanel->setVisible(!entries.isEmpty());
    views.runChain = run[QStringLiteral("chain")].toString();
    views.loadingRun = true;
    views.runList->clear();
    QString reason;
    for (const QJsonValue &value : entries) {
        const QJsonObject entry = value.toObject();
        const QString state = entry[QStringLiteral("state")].toString();
        QString stateText = QCoreApplication::translate("ChainRun", "Waiting");
        if (state == QLatin1String("running")) {
            stateText = QCoreApplication::translate("ChainRun", "Running…");
        } else if (state == QLatin1String("done")) {
            stateText = QCoreApplication::translate("ChainRun", "Done");
        } else if (state == QLatin1String("failed")) {
            stateText = QCoreApplication::translate("ChainRun", "Failed");
            reason = entry[QStringLiteral("reason")].toString();
        }
        const int status = entry[QStringLiteral("status")].toInt();
        const qint64 duration = entry[QStringLiteral("duration_us")].toInteger();
        auto *item = new QTreeWidgetItem(views.runList, {entry[QStringLiteral("name")].toString(), stateText,
                                                         status > 0 ? QString::number(status) : QString(), duration > 0 ? formatDuration(duration) : QString()});
        if (state == QLatin1String("failed")) {
            item->setForeground(1, errorColor());
        }
    }
    if (QTreeWidgetItem *selected = views.runList->topLevelItem(run[QStringLiteral("selected")].toInt())) {
        views.runList->setCurrentItem(selected);
    }
    views.loadingRun = false;
    views.runReason->setText(reason);
    views.runReason->setToolTip(reason);
    const QString restart = run[QStringLiteral("restart")].toString();
    views.restartRun->setText(QCoreApplication::translate("ChainRun", "Restart from %1").arg(restart));
    views.restartRun->setVisible(!restart.isEmpty());
}

QMenu *ResponseView::contextMenu(const QPoint &position) {
    QMenu *menu = createStandardContextMenu(position);
    menu->addSeparator();
    QAction *source = menu->addAction(QCoreApplication::translate("ResponseView", "Use as action source"));
    source->setEnabled(views.paths);
    const QTextCursor cursor = cursorForPosition(position);
    const int line = cursor.blockNumber();
    const int column = cursor.positionInBlock();
    QObject::connect(source, &QAction::triggered, menu, [line, column]() {
        sendCommand({{"command", "action_source"}, {"line", line}, {"column", column}});
    });
    return menu;
}

void bridge_set_action_pending(const char *text, size_t length) {
    const QString message = QString::fromUtf8(text, static_cast<qsizetype>(length));
    if (message.isEmpty()) {
        mainWindow->statusBar()->clearMessage();
    } else {
        mainWindow->statusBar()->showMessage(message);
    }
}

void bridge_set_action_problem(const char *problem, size_t length) {
    if (views.actionDialog == nullptr) {
        return;
    }
    const QString text = QString::fromUtf8(problem, static_cast<qsizetype>(length));
    if (text.isEmpty()) {
        views.actionDialog->accept();
        return;
    }
    views.actionProblem->setText(text);
    views.actionProblem->show();
}

void bridge_set_environments(const char *data, size_t length) {
    const QJsonObject selector = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    {
        const QSignalBlocker blocker(views.environmentSelector);
        views.environmentSelector->clear();
        views.environmentAPI = selector[QStringLiteral("api")].toString();
        for (const QJsonValue &value : selector[QStringLiteral("environments")].toArray()) {
            const QJsonObject environment = value.toObject();
            views.environmentSelector->addItem(environment[QStringLiteral("label")].toString(), environment[QStringLiteral("id")].toString());
        }
        views.environmentSelector->setCurrentIndex(views.environmentSelector->findData(selector[QStringLiteral("active")].toString()));
        views.environmentSelector->setEnabled(!views.environmentAPI.isEmpty());
        views.insecureIndicator->setVisible(selector[QStringLiteral("insecure")].toBool());
    }
    // Whether references have a value depends on the active environment.
    TemplateEdit::rehighlightAll();
    for (QAbstractItemView *view : mainWindow->findChildren<QAbstractItemView *>()) {
        view->viewport()->update();
    }
    updateActions();
}

void bridge_set_secret_states(const char *data, size_t length) {
    const QJsonObject states = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    if (states[QStringLiteral("api")].toString() != views.apiID) {
        return;
    }
    views.secretStates = states[QStringLiteral("states")].toObject();
    const QString error = states[QStringLiteral("error")].toString();
    views.secretStatus->setText(error);
    views.secretStatus->setVisible(!error.isEmpty());
    views.revealedSecret.clear();
    showEnvironmentSecrets();
}

void bridge_show_secret_value(const char *environment, size_t environment_length, const char *secret, size_t secret_length,
                              const char *value, size_t value_length) {
    if (QString::fromUtf8(environment, static_cast<qsizetype>(environment_length)) != views.apiEnvironmentID) {
        return;
    }
    views.revealedSecret = QString::fromUtf8(secret, static_cast<qsizetype>(secret_length));
    showEnvironmentSecrets(QString::fromUtf8(value, static_cast<qsizetype>(value_length)));
}

void bridge_set_editor_title(const char *name, size_t length, int modified) {
    const QString text = QString::fromUtf8(name, static_cast<qsizetype>(length));
    views.editorTitle->setText(modified ? QCoreApplication::translate("RequestEditor", "%1 • modified").arg(text) : text);
}

void bridge_set_environment_modified(const char *id, size_t length, int modified) {
    const QString environmentID = QString::fromUtf8(id, static_cast<qsizetype>(length));
    for (qsizetype idx = 0; idx < views.apiEnvironments.size(); ++idx) {
        QJsonObject environment = views.apiEnvironments.at(idx).toObject();
        if (environment[QStringLiteral("id")].toString() == environmentID) {
            environment[QStringLiteral("modified")] = modified != 0;
            views.apiEnvironments[idx] = environment;
            if (QListWidgetItem *item = views.environmentList->item(static_cast<int>(idx))) {
                item->setText(environmentText(environment));
            }
        }
    }
}

void bridge_set_environment_base_url(const char *id, size_t id_length, const char *base_url, size_t base_url_length,
                                     const char *problem, size_t problem_length) {
    const QString environmentID = QString::fromUtf8(id, static_cast<qsizetype>(id_length));
    const QString baseURL = QString::fromUtf8(base_url, static_cast<qsizetype>(base_url_length));
    const QString text = QString::fromUtf8(problem, static_cast<qsizetype>(problem_length));
    for (qsizetype idx = 0; idx < views.apiEnvironments.size(); ++idx) {
        QJsonObject environment = views.apiEnvironments.at(idx).toObject();
        if (environment[QStringLiteral("id")].toString() == environmentID) {
            environment[QStringLiteral("base_url")] = baseURL;
            environment[QStringLiteral("base_url_problem")] = text;
            views.apiEnvironments[idx] = environment;
        }
    }
    if (environmentID != views.apiEnvironmentID) {
        return;
    }
    if (views.environmentBaseURL->text() != baseURL) {
        views.loadingAPI = true;
        views.environmentBaseURL->setText(baseURL);
        views.loadingAPI = false;
    }
    showBaseURLProblem(text);
}

void bridge_show_message(const char *text, size_t length) {
    auto *box = new QMessageBox(QMessageBox::Information, QCoreApplication::translate("MainWindow", "Alviss"),
                                QString::fromUtf8(text, static_cast<qsizetype>(length)), QMessageBox::Ok, mainWindow);
    box->setAttribute(Qt::WA_DeleteOnClose);
    box->open();
}

void bridge_confirm(const char *text, size_t length, uintptr_t handle) {
    auto *box = new QMessageBox(QMessageBox::Question, QCoreApplication::translate("MainWindow", "Alviss"),
                                QString::fromUtf8(text, static_cast<qsizetype>(length)), QMessageBox::Yes | QMessageBox::No, mainWindow);
    box->setDefaultButton(QMessageBox::No);
    box->setAttribute(Qt::WA_DeleteOnClose);
    QObject::connect(box, &QMessageBox::finished, box, [handle](int result) {
        bridgeConfirmed(handle, result == QMessageBox::Yes);
    });
    box->open();
}

void bridge_ask_password(const char *text, size_t length, int create, uintptr_t handle) {
    auto *dialog = new QDialog(mainWindow);
    dialog->setWindowTitle(QCoreApplication::translate("Vault", "Vault"));
    dialog->setAttribute(Qt::WA_DeleteOnClose);
    auto *layout = new QVBoxLayout(dialog);
    auto *label = new QLabel(QString::fromUtf8(text, static_cast<qsizetype>(length)));
    label->setWordWrap(true);
    layout->addWidget(label);
    auto *password = new QLineEdit();
    password->setEchoMode(QLineEdit::Password);
    password->setPlaceholderText(QCoreApplication::translate("Vault", "Master password"));
    layout->addWidget(password);
    QLineEdit *repeated = nullptr;
    if (create != 0) {
        repeated = new QLineEdit();
        repeated->setEchoMode(QLineEdit::Password);
        repeated->setPlaceholderText(QCoreApplication::translate("Vault", "Repeat the master password"));
        layout->addWidget(repeated);
    }
    auto *buttons = new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel);
    layout->addWidget(buttons);
    auto update = [password, repeated, buttons]() {
        const bool valid = !password->text().isEmpty() && (repeated == nullptr || repeated->text() == password->text());
        buttons->button(QDialogButtonBox::Ok)->setEnabled(valid);
    };
    update();
    QObject::connect(password, &QLineEdit::textChanged, dialog, update);
    if (repeated != nullptr) {
        QObject::connect(repeated, &QLineEdit::textChanged, dialog, update);
    }
    QObject::connect(buttons, &QDialogButtonBox::accepted, dialog, &QDialog::accept);
    QObject::connect(buttons, &QDialogButtonBox::rejected, dialog, &QDialog::reject);
    // The handle goes back exactly once, when the dialog finishes.
    QObject::connect(dialog, &QDialog::finished, dialog, [handle, password](int result) {
        QByteArray entered = result == QDialog::Accepted ? password->text().toUtf8() : QByteArray();
        bridgePasswordEntered(handle, entered.data(), static_cast<size_t>(entered.size()), result == QDialog::Accepted);
        entered.fill('\0');
        password->clear();
    });
    dialog->open();
}

void bridge_appearance(unsigned int *colors, int count, char *style_name, size_t style_name_size) {
    const QPalette palette = QApplication::palette();
    const HighlightColors highlight = highlightColors();
    const QColor values[] = {
        palette.color(QPalette::Window), palette.color(QPalette::WindowText),
        palette.color(QPalette::Base), palette.color(QPalette::Text),
        palette.color(QPalette::Button), palette.color(QPalette::ButtonText),
        palette.color(QPalette::Highlight), palette.color(QPalette::HighlightedText),
        palette.color(QPalette::ToolTipBase), palette.color(QPalette::ToolTipText),
        palette.color(QPalette::Disabled, QPalette::Text), palette.color(QPalette::PlaceholderText),
        highlight.key, highlight.string, highlight.number, highlight.literal, highlight.comment,
    };
    for (int idx = 0; idx < count; ++idx) {
        colors[idx] = idx < static_cast<int>(std::size(values)) ? values[idx].rgb() & 0xFFFFFF : 0;
    }
    const QByteArray name = QApplication::style()->name().toUtf8();
    std::strncpy(style_name, name.constData(), style_name_size);
    if (style_name_size > 0) {
        style_name[style_name_size - 1] = '\0';
    }
}

int bridge_response_loading(void) {
    return views.responseView->isLoading();
}

void bridge_set_response_path(const char *path, size_t length) {
    views.responsePath->setText(QString::fromUtf8(path, static_cast<qsizetype>(length)));
}

void bridge_show_search(const char *summary, size_t length, uintptr_t source) {
    const QJsonObject result = QJsonDocument::fromJson(QByteArray(summary, static_cast<qsizetype>(length))).object();
    if (result[QStringLiteral("serial")].toInt() != views.searchSerial) {
        if (source != 0) {
            bridgeSearchRelease(source);
        }
        return;
    }
    const QString error = result[QStringLiteral("error")].toString();
    if (!error.isEmpty()) {
        const int offset = result[QStringLiteral("error_offset")].toInt();
        views.searchCount = 0;
        views.responseView->setSearch(source, {});
        markSearchError(offset);
        const QString message = QCoreApplication::translate("Search", "Invalid at position %1: %2").arg(offset + 1).arg(error);
        views.searchField->setToolTip(message);
        updateSearchStatus();
        views.searchStatus->setText(message);
        return;
    }
    std::vector<int> folds;
    for (const QJsonValue &line : result[QStringLiteral("folds")].toArray()) {
        folds.push_back(line.toInt());
    }
    views.searchCount = result[QStringLiteral("count")].toInt();
    views.searchTotal = result[QStringLiteral("total")].toInt();
    views.searchCurrent = -1;
    views.responseView->setSearch(source, folds);
    updateSearchStatus();
}

void bridge_search(const char *mode, const char *expression, int case_sensitive) {
    {
        const QSignalBlocker modeBlocker(views.searchMode);
        const QSignalBlocker caseBlocker(views.matchCase);
        const QSignalBlocker fieldBlocker(views.searchField);
        views.searchMode->setCurrentIndex(qMax(0, views.searchMode->findData(QString::fromUtf8(mode))));
        views.matchCase->setChecked(case_sensitive != 0);
        views.searchField->setText(QString::fromUtf8(expression));
    }
    searchChanged();
}

int bridge_search_count(void) {
    return views.searchCount;
}

void bridge_search_status(char *status, size_t size) {
    const QByteArray text = views.searchStatus->text().toUtf8();
    if (size == 0) {
        return;
    }
    const size_t length = qMin(size - 1, static_cast<size_t>(text.size()));
    std::memcpy(status, text.constData(), length);
    status[length] = '\0';
}

int bridge_search_next(int backwards) {
    return moveToMatch(backwards != 0);
}

void bridge_response_render(void) {
    views.responseView->resize(600, 400);
    views.responseView->viewport()->grab();
}

void bridge_response_set_view_all(int all) {
    views.viewAll->setChecked(all != 0);
}

int bridge_response_click_fold(int line, int right) {
    return views.responseView->clickFold(line, right != 0);
}

int bridge_response_line_visible(int line) {
    const QTextBlock block = views.responseView->document()->findBlockByNumber(line);
    return block.isValid() && block.isVisible();
}

char *bridge_decode_text(const char *charset, const char *data, size_t length, size_t *result_length) {
    QStringDecoder decoder(charset);
    if (!decoder.isValid()) {
        return nullptr;
    }
    const QString text = decoder.decode(QByteArrayView(data, static_cast<qsizetype>(length)));
    const QByteArray utf8 = text.toUtf8();
    char *result = static_cast<char *>(std::malloc(utf8.size() > 0 ? static_cast<size_t>(utf8.size()) : 1));
    if (result == nullptr) {
        return nullptr;
    }
    std::memcpy(result, utf8.constData(), static_cast<size_t>(utf8.size()));
    *result_length = static_cast<size_t>(utf8.size());
    return result;
}
