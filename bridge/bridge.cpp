#include "bridge.h"
#include "_cgo_export.h"

#include <QAbstractItemModel>
#include <QApplication>
#include <QAction>
#include <QCheckBox>
#include <QCloseEvent>
#include <QComboBox>
#include <QCoreApplication>
#include <QDropEvent>
#include <QFileDialog>
#include <QFileInfo>
#include <QFontDatabase>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QInputDialog>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QLocale>
#include <QMainWindow>
#include <QMenu>
#include <QMenuBar>
#include <QMessageBox>
#include <QMetaObject>
#include <QPalette>
#include <QPixmap>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QRegularExpression>
#include <QSplitter>
#include <QStandardItemModel>
#include <QStringDecoder>
#include <QStyle>
#include <QStyleHints>
#include <QSyntaxHighlighter>
#include <QTabWidget>
#include <QTableWidget>
#include <QTextCharFormat>
#include <QTextCursor>
#include <QThread>
#include <QTimer>
#include <QTreeView>
#include <QVBoxLayout>

#include <climits>
#include <cstdlib>
#include <cstring>
#include <functional>
#include <iterator>
#include <memory>
#include <vector>

namespace {

// QApplication keeps references to argc and argv for its whole lifetime.
int argCount = 1;
char appName[] = "alviss";
char *argValues[] = {appName, nullptr};

enum class Language { Text, Json, Xml };

// HighlightColors are the syntax highlighting colors of the raw view.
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
#if QT_VERSION >= QT_VERSION_CHECK(6, 8, 0)
    QGuiApplication::styleHints()->setColorScheme(Qt::ColorScheme::Dark);
#endif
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
        setCurrentBlockState(0);
        switch (currentLanguage) {
        case Language::Json:
            highlightJson(text);
            break;
        case Language::Xml:
            highlightXml(text);
            break;
        case Language::Text:
            break;
        }
    }

private:
    static constexpr int insideComment = 1;

    void apply(const QString &text, const QRegularExpression &pattern, const QColor &color, int group = 0) {
        QTextCharFormat format;
        format.setForeground(color);
        auto matches = pattern.globalMatch(text);
        while (matches.hasNext()) {
            auto match = matches.next();
            setFormat(match.capturedStart(group), match.capturedLength(group), format);
        }
    }

    void highlightJson(const QString &text) {
        static const QRegularExpression literal(QStringLiteral("\\b(?:true|false|null)\\b"));
        static const QRegularExpression number(QStringLiteral("-?\\b\\d+(?:\\.\\d+)?(?:[eE][+-]?\\d+)?\\b"));
        static const QRegularExpression string(QStringLiteral("\"(?:[^\"\\\\]|\\\\.)*\""));
        static const QRegularExpression key(QStringLiteral("(\"(?:[^\"\\\\]|\\\\.)*\")\\s*:"));
        const HighlightColors colors = highlightColors();
        apply(text, literal, colors.literal);
        apply(text, number, colors.number);
        apply(text, string, colors.string);
        apply(text, key, colors.key, 1);
    }

    void highlightXml(const QString &text) {
        static const QRegularExpression attribute(QStringLiteral("([A-Za-z_][\\w:.-]*)\\s*="));
        static const QRegularExpression value(QStringLiteral("\"[^\"]*\"|'[^']*'"));
        static const QRegularExpression tag(QStringLiteral("</?[A-Za-z_][\\w:.-]*|<\\?[\\w:.-]*|\\?>|/?>"));
        const HighlightColors colors = highlightColors();
        apply(text, attribute, colors.literal, 1);
        apply(text, value, colors.string);
        apply(text, tag, colors.key);
        highlightXmlComments(text);
    }

    void highlightXmlComments(const QString &text) {
        QTextCharFormat format;
        format.setForeground(highlightColors().comment);
        qsizetype start = previousBlockState() == insideComment ? 0 : text.indexOf(QStringLiteral("<!--"));
        while (start >= 0) {
            qsizetype end = text.indexOf(QStringLiteral("-->"), start);
            if (end < 0) {
                setFormat(start, text.length() - start, format);
                setCurrentBlockState(insideComment);
                return;
            }
            setFormat(start, end + 3 - start, format);
            start = text.indexOf(QStringLiteral("<!--"), end + 3);
        }
    }

    Language currentLanguage = Language::Text;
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

// JsonTreeModel shows a response tree whose data stays in Go. It asks Go for
// the children of a node when the view needs them, in batches.
class JsonTreeModel : public QAbstractItemModel {
public:
    ~JsonTreeModel() override {
        clear();
    }

    // setTree shows the tree referenced by treeHandle, which may be 0, and
    // releases the previous one. Ownership of treeHandle passes to the model.
    void setTree(uintptr_t treeHandle) {
        beginResetModel();
        clear();
        handle = treeHandle;
        if (handle != 0) {
            root.count = bridgeTreeChildCount(handle, -1);
        }
        endResetModel();
    }

    QString path(const QModelIndex &index) const {
        if (handle == 0 || !index.isValid()) {
            return {};
        }
        size_t length = 0;
        char *data = bridgeTreePath(handle, nodeFor(index)->id, &length);
        const QString text = QString::fromUtf8(data, static_cast<qsizetype>(length));
        std::free(data);
        return text;
    }

    QModelIndex index(int row, int column, const QModelIndex &parent = {}) const override {
        const Node *parentNode = nodeFor(parent);
        if (row < 0 || row >= static_cast<int>(parentNode->children.size()) || column < 0 || column > 1) {
            return {};
        }
        return createIndex(row, column, parentNode->children[static_cast<size_t>(row)].get());
    }

    QModelIndex parent(const QModelIndex &child) const override {
        if (!child.isValid()) {
            return {};
        }
        const Node *node = nodeFor(child);
        if (node->parent == &root) {
            return {};
        }
        return createIndex(node->parent->row, 0, node->parent);
    }

    int rowCount(const QModelIndex &parent = {}) const override {
        if (parent.column() > 0) {
            return 0;
        }
        return static_cast<int>(nodeFor(parent)->children.size());
    }

    int columnCount(const QModelIndex & = {}) const override {
        return 2;
    }

    bool hasChildren(const QModelIndex &parent = {}) const override {
        const Node *node = nodeFor(parent);
        if (node == &root) {
            return handle != 0 && root.count > 0;
        }
        return parent.column() == 0 && node->container && !node->empty;
    }

    bool canFetchMore(const QModelIndex &parent) const override {
        if (!hasChildren(parent)) {
            return false;
        }
        const Node *node = nodeFor(parent);
        return node->count < 0 || static_cast<qint64>(node->children.size()) < node->count;
    }

    void fetchMore(const QModelIndex &parent) override {
        if (!canFetchMore(parent)) {
            return;
        }
        Node *node = nodeFor(parent);
        if (node->count < 0) {
            node->count = bridgeTreeChildCount(handle, node->id);
        }
        const qint64 first = static_cast<qint64>(node->children.size());
        const qint64 count = qMin<qint64>(batchSize, node->count - first);
        if (count <= 0) {
            return;
        }
        size_t length = 0;
        char *data = bridgeTreeChildren(handle, node->id, first, count, &length);
        const QJsonArray children = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).array();
        std::free(data);
        if (children.isEmpty()) {
            return;
        }
        beginInsertRows(parent, static_cast<int>(first), static_cast<int>(first + children.size() - 1));
        for (const QJsonValue &value : children) {
            const QJsonObject entry = value.toObject();
            auto child = std::make_unique<Node>();
            child->id = entry[QStringLiteral("id")].toInteger();
            child->label = entry[QStringLiteral("label")].toString();
            child->value = entry[QStringLiteral("value")].toString();
            child->kind = entry[QStringLiteral("kind")].toString();
            child->container = child->kind == QLatin1String("object") || child->kind == QLatin1String("array");
            child->empty = entry[QStringLiteral("empty")].toBool();
            child->parent = node;
            child->row = static_cast<int>(node->children.size());
            node->children.push_back(std::move(child));
        }
        endInsertRows();
    }

    QVariant data(const QModelIndex &index, int role) const override {
        if (!index.isValid() || role != Qt::DisplayRole) {
            return {};
        }
        const Node *node = nodeFor(index);
        if (index.column() == 0) {
            return node->label;
        }
        if (!node->container) {
            return node->value;
        }
        const bool object = node->kind == QLatin1String("object");
        if (node->empty) {
            return object ? QStringLiteral("{}") : QStringLiteral("[]");
        }
        if (node->count >= 0) {
            return object ? QCoreApplication::translate("ResponseTree", "{%1}").arg(node->count)
                          : QCoreApplication::translate("ResponseTree", "[%1]").arg(node->count);
        }
        return object ? QStringLiteral("{…}") : QStringLiteral("[…]");
    }

    QVariant headerData(int section, Qt::Orientation orientation, int role) const override {
        if (orientation != Qt::Horizontal || role != Qt::DisplayRole) {
            return {};
        }
        return section == 0 ? QCoreApplication::translate("ResponseTree", "Name")
                            : QCoreApplication::translate("ResponseTree", "Value");
    }

private:
    struct Node {
        qint64 id = -1;
        Node *parent = nullptr;
        int row = 0;
        QString label;
        QString value;
        QString kind;
        bool container = false;
        bool empty = false;
        // count is the number of children, or -1 while unknown.
        qint64 count = -1;
        std::vector<std::unique_ptr<Node>> children;
    };

    static constexpr qint64 batchSize = 1000;

    Node *nodeFor(const QModelIndex &index) const {
        return index.isValid() ? static_cast<Node *>(index.internalPointer()) : const_cast<Node *>(&root);
    }

    void clear() {
        root.children.clear();
        root.count = -1;
        if (handle != 0) {
            bridgeTreeRelease(handle);
            handle = 0;
        }
    }

    Node root;
    uintptr_t handle = 0;
};

// Bodies are loaded into the raw view in portions of this size, so that the
// event loop keeps running. Bodies above highlightLimit are not highlighted.
constexpr qsizetype loadChunkSize = 256 * 1024;
constexpr qsizetype highlightLimit = 2 * 1024 * 1024;

struct Actions {
    QAction *newWorkspace = nullptr;
    QAction *openWorkspace = nullptr;
    QAction *save = nullptr;
    QAction *closeWorkspace = nullptr;
    QAction *quit = nullptr;
    QAction *newAPI = nullptr;
    QAction *newGroup = nullptr;
    QAction *newRequest = nullptr;
    QAction *rename = nullptr;
    QAction *duplicate = nullptr;
    QAction *remove = nullptr;
    QAction *send = nullptr;
    QAction *cancel = nullptr;
};

struct Views {
    QSplitter *columns = nullptr;
    QTreeView *workspaceTree = nullptr;
    QStandardItemModel *workspaceModel = nullptr;
    bool workspaceOpen = false;
    bool workspaceReadOnly = false;
    bool workspaceModified = false;
    QString workspaceTitle;
    QWidget *editor = nullptr;
    QLabel *requestTitle = nullptr;
    // loadingRequest suppresses change notifications while the bridge fills
    // the editor.
    bool loadingRequest = false;
    bool requestLoaded = false;
    bool sending = false;
    QComboBox *method = nullptr;
    QLineEdit *url = nullptr;
    QPushButton *send = nullptr;
    QPushButton *cancel = nullptr;
    QTableWidget *query = nullptr;
    QTableWidget *headers = nullptr;
    QPlainTextEdit *requestBody = nullptr;
    QLabel *status = nullptr;
    QLabel *duration = nullptr;
    QLabel *size = nullptr;
    QLabel *notice = nullptr;
    QTabWidget *bodyTabs = nullptr;
    QCheckBox *pretty = nullptr;
    QPlainTextEdit *responseBody = nullptr;
    SyntaxHighlighter *highlighter = nullptr;
    QTreeView *tree = nullptr;
    JsonTreeModel *treeModel = nullptr;
    QLineEdit *path = nullptr;
    QTableWidget *responseHeaders = nullptr;
    QTableWidget *metrics = nullptr;
    QPlainTextEdit *effectiveRequest = nullptr;
    QByteArray originalBody;
    QByteArray prettyBody;
    // The body being loaded into the raw view. loadGeneration changes
    // whenever loading starts, which stops pending portions of older loads.
    QByteArray loadingData;
    qsizetype loadPosition = 0;
    int loadGeneration = 0;
    bool loading = false;
};

constexpr int rawTab = 0;
constexpr int treeTab = 1;

constexpr int idRole = Qt::UserRole;
constexpr int kindRole = Qt::UserRole + 1;

// Both objects live until the process exits.
QApplication *application = nullptr;
QMainWindow *mainWindow = nullptr;
Views views;
Actions actions;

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
    actions.newAPI->setEnabled(writable);
    actions.newGroup->setEnabled(writable && hasAPI);
    actions.newRequest->setEnabled(writable && hasAPI);
    actions.rename->setEnabled(writable && selected);
    actions.duplicate->setEnabled(writable && selected);
    actions.remove->setEnabled(writable && selected);
    actions.send->setEnabled(views.requestLoaded && !views.sending);
    actions.cancel->setEnabled(views.sending);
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
    return table;
}

void addRow(QTableWidget *table, const QString &name, const QString &value, bool enabled) {
    const int row = table->rowCount();
    table->insertRow(row);
    auto *enabledItem = new QTableWidgetItem();
    enabledItem->setFlags(Qt::ItemIsUserCheckable | Qt::ItemIsEnabled | Qt::ItemIsSelectable);
    enabledItem->setCheckState(enabled ? Qt::Checked : Qt::Unchecked);
    table->setItem(row, 0, enabledItem);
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

QByteArray editorState() {
    QJsonObject state;
    state[QStringLiteral("method")] = views.method->currentText().trimmed();
    state[QStringLiteral("url")] = views.url->text().trimmed();
    state[QStringLiteral("query")] = rowsToJson(views.query);
    state[QStringLiteral("headers")] = rowsToJson(views.headers);
    state[QStringLiteral("body")] = views.requestBody->toPlainText();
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

void watchTable(QTableWidget *table) {
    QObject::connect(table->model(), &QAbstractItemModel::dataChanged, table, editorChanged);
    QObject::connect(table->model(), &QAbstractItemModel::rowsRemoved, table, editorChanged);
    QObject::connect(table->model(), &QAbstractItemModel::rowsInserted, table, editorChanged);
}

QWidget *createRequestEditor() {
    auto *editor = new QWidget();
    auto *layout = new QVBoxLayout(editor);
    views.editor = editor;

    views.requestTitle = new QLabel();
    QFont titleFont = views.requestTitle->font();
    titleFont.setBold(true);
    views.requestTitle->setFont(titleFont);
    layout->addWidget(views.requestTitle);

    auto *line = new QHBoxLayout();
    views.method = new QComboBox();
    views.method->setEditable(true);
    views.method->setInsertPolicy(QComboBox::NoInsert);
    views.method->addItems({"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"});
    views.url = new QLineEdit();
    views.url->setPlaceholderText(QCoreApplication::translate("RequestEditor", "https://api.example.org/resource"));
    views.send = new QPushButton(QCoreApplication::translate("RequestEditor", "Send"));
    views.cancel = new QPushButton(QCoreApplication::translate("RequestEditor", "Cancel"));
    views.cancel->setEnabled(false);
    line->addWidget(views.method);
    line->addWidget(views.url, 1);
    line->addWidget(views.send);
    line->addWidget(views.cancel);
    layout->addLayout(line);

    auto *tabs = new QTabWidget();
    views.query = createRowTable();
    views.headers = createRowTable();
    views.requestBody = new QPlainTextEdit();
    views.requestBody->setFont(QFontDatabase::systemFont(QFontDatabase::FixedFont));
    tabs->addTab(createRowEditor(views.query), QCoreApplication::translate("RequestEditor", "Query"));
    tabs->addTab(createRowEditor(views.headers), QCoreApplication::translate("RequestEditor", "Headers"));
    tabs->addTab(views.requestBody, QCoreApplication::translate("RequestEditor", "Body"));
    layout->addWidget(tabs);

    QObject::connect(views.send, &QPushButton::clicked, editor, requestSend);
    QObject::connect(views.url, &QLineEdit::returnPressed, editor, requestSend);
    QObject::connect(views.cancel, &QPushButton::clicked, editor, []() { bridgeCancelRequested(); });
    QObject::connect(views.method, &QComboBox::currentTextChanged, editor, editorChanged);
    QObject::connect(views.url, &QLineEdit::textChanged, editor, editorChanged);
    QObject::connect(views.requestBody, &QPlainTextEdit::textChanged, editor, editorChanged);
    watchTable(views.query);
    watchTable(views.headers);
    return editor;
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

void loadNextChunk(int generation) {
    if (generation != views.loadGeneration) {
        return;
    }
    const QByteArray &data = views.loadingData;
    qsizetype end = qMin(views.loadPosition + loadChunkSize, data.size());
    while (end < data.size() && (static_cast<unsigned char>(data[end]) & 0xC0) == 0x80) {
        --end;
    }
    QTextCursor cursor(views.responseBody->document());
    cursor.movePosition(QTextCursor::End);
    cursor.insertText(QString::fromUtf8(data.constData() + views.loadPosition, end - views.loadPosition));
    views.loadPosition = end;
    if (views.loadPosition < data.size()) {
        QTimer::singleShot(0, views.responseBody, [generation]() { loadNextChunk(generation); });
        return;
    }
    views.loading = false;
    views.loadingData.clear();
}

void showBody() {
    const bool pretty = views.pretty->isChecked() && !views.prettyBody.isEmpty();
    ++views.loadGeneration;
    views.responseBody->clear();
    views.loadingData = pretty ? views.prettyBody : views.originalBody;
    views.loadPosition = 0;
    views.highlighter->setDocument(views.loadingData.size() <= highlightLimit ? views.responseBody->document() : nullptr);
    views.loading = !views.loadingData.isEmpty();
    if (views.loading) {
        loadNextChunk(views.loadGeneration);
    }
}

void expandToLevel(int level) {
    views.tree->collapseAll();
    std::function<void(const QModelIndex &, int)> expand = [&](const QModelIndex &parent, int depth) {
        while (views.treeModel->canFetchMore(parent)) {
            views.treeModel->fetchMore(parent);
        }
        if (depth > level) {
            return;
        }
        for (int row = 0; row < views.treeModel->rowCount(parent); ++row) {
            const QModelIndex child = views.treeModel->index(row, 0, parent);
            if (views.treeModel->hasChildren(child)) {
                expand(child, depth + 1);
                views.tree->expand(child);
            }
        }
    };
    expand(QModelIndex(), 1);
}

QWidget *createTreeView() {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    auto *buttons = new QHBoxLayout();
    auto *collapseAll = new QPushButton(QCoreApplication::translate("ResponseTree", "Collapse all"));
    auto *levelOne = new QPushButton(QCoreApplication::translate("ResponseTree", "Level 1"));
    auto *levelTwo = new QPushButton(QCoreApplication::translate("ResponseTree", "Level 2"));
    auto *expandAll = new QPushButton(QCoreApplication::translate("ResponseTree", "Expand all"));
    buttons->addWidget(collapseAll);
    buttons->addWidget(levelOne);
    buttons->addWidget(levelTwo);
    buttons->addWidget(expandAll);
    buttons->addStretch();
    layout->addLayout(buttons);

    views.treeModel = new JsonTreeModel();
    views.tree = new QTreeView();
    views.tree->setUniformRowHeights(true);
    views.tree->setModel(views.treeModel);
    views.treeModel->setParent(views.tree);
    views.tree->header()->setSectionResizeMode(0, QHeaderView::Interactive);
    views.tree->header()->setStretchLastSection(true);
    layout->addWidget(views.tree);

    views.path = new QLineEdit();
    views.path->setReadOnly(true);
    views.path->setPlaceholderText(QCoreApplication::translate("ResponseTree", "Select a node to see its path"));
    layout->addWidget(views.path);

    QObject::connect(collapseAll, &QPushButton::clicked, views.tree, []() { views.tree->collapseAll(); });
    QObject::connect(levelOne, &QPushButton::clicked, views.tree, []() { expandToLevel(1); });
    QObject::connect(levelTwo, &QPushButton::clicked, views.tree, []() { expandToLevel(2); });
    QObject::connect(expandAll, &QPushButton::clicked, views.tree, []() { expandToLevel(INT_MAX); });
    QObject::connect(views.tree->selectionModel(), &QItemSelectionModel::currentChanged, views.tree,
                     [](const QModelIndex &current) { views.path->setText(views.treeModel->path(current)); });
    return container;
}

QWidget *createResponseView() {
    auto *view = new QWidget();
    auto *layout = new QVBoxLayout(view);
    auto *summary = new QHBoxLayout();
    views.status = new QLabel();
    views.status->setTextInteractionFlags(Qt::TextSelectableByMouse);
    views.duration = new QLabel();
    views.size = new QLabel();
    summary->addWidget(views.status, 1);
    summary->addWidget(views.duration);
    summary->addWidget(views.size);
    views.notice = new QLabel();
    views.notice->setWordWrap(true);
    views.notice->hide();
    layout->addLayout(summary);
    layout->addWidget(views.notice);

    auto *tabs = new QTabWidget();
    auto *rawTabWidget = new QWidget();
    auto *rawLayout = new QVBoxLayout(rawTabWidget);
    views.pretty = new QCheckBox(QCoreApplication::translate("ResponseView", "Pretty-print"));
    views.pretty->setChecked(true);
    views.pretty->setEnabled(false);
    views.responseBody = new QPlainTextEdit();
    views.responseBody->setReadOnly(true);
    views.responseBody->setUndoRedoEnabled(false);
    views.responseBody->setFont(QFontDatabase::systemFont(QFontDatabase::FixedFont));
    views.highlighter = new SyntaxHighlighter(views.responseBody->document());
    rawLayout->addWidget(views.pretty);
    rawLayout->addWidget(views.responseBody);
    QObject::connect(views.pretty, &QCheckBox::toggled, view, showBody);

    views.bodyTabs = new QTabWidget();
    views.bodyTabs->addTab(rawTabWidget, QCoreApplication::translate("ResponseView", "Raw"));
    views.bodyTabs->addTab(createTreeView(), QCoreApplication::translate("ResponseView", "Tree"));
    views.bodyTabs->setTabEnabled(treeTab, false);
    auto *bodyTab = views.bodyTabs;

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

constexpr int nameRole = Qt::UserRole + 2;

QIcon iconFor(const QString &kind) {
    QStyle *style = QApplication::style();
    if (kind == QLatin1String("api")) {
        return style->standardIcon(QStyle::SP_DriveNetIcon);
    }
    if (kind == QLatin1String("group")) {
        return style->standardIcon(QStyle::SP_DirIcon);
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
        item->setDropEnabled(kind != QLatin1String("request"));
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
        menu.addAction(actions.newGroup);
        menu.addAction(actions.newRequest);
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

    QMenu *workspace = window->menuBar()->addMenu(QCoreApplication::translate("Menu", "&Workspace"));
    actions.newAPI = addAction(workspace, QCoreApplication::translate("Menu", "New &API…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_A)}, []() {
        createElement("new_api", QCoreApplication::translate("Menu", "New API"), QCoreApplication::translate("Workspace", "New API"));
    });
    actions.newGroup = addAction(workspace, QCoreApplication::translate("Menu", "New &group…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_G)}, []() {
        createElement("new_group", QCoreApplication::translate("Menu", "New group"), QCoreApplication::translate("Workspace", "New group"));
    });
    actions.newRequest = addAction(workspace, QCoreApplication::translate("Menu", "New &request…"), {QKeySequence(Qt::CTRL | Qt::SHIFT | Qt::Key_R)}, []() {
        createElement("new_request", QCoreApplication::translate("Menu", "New request"), QCoreApplication::translate("Workspace", "New request"));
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

QMainWindow *createMainWindow(int width, int height) {
    auto *window = new MainWindow();
    window->setWindowTitle(QCoreApplication::translate("MainWindow", "Alviss"));
    auto *splitter = new QSplitter(Qt::Horizontal);
    views.columns = splitter;
    splitter->addWidget(new Column(createWorkspaceTree()));
    splitter->addWidget(new Column(createRequestEditor()));
    splitter->addWidget(new Column(createResponseView()));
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
    applyDarkAppearance();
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
}

void bridge_measure_main_window(int width, int height, int *sizes, int count) {
    QGuiApplication::setQuitOnLastWindowClosed(false);
    QMainWindow *window = createMainWindow(width, height);
    window->show();
    for (int pass = 0; pass < 3; ++pass) {
        QCoreApplication::processEvents();
    }
    const QList<int> current = static_cast<QSplitter *>(window->centralWidget())->sizes();
    for (int idx = 0; idx < count; ++idx) {
        sizes[idx] = idx < current.size() ? current[idx] : 0;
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
    }
}

void bridge_show_response(const char *view, size_t view_length,
                          const char *body, size_t body_length,
                          const char *pretty_body, size_t pretty_body_length,
                          uintptr_t tree_handle) {
    const QJsonObject response = QJsonDocument::fromJson(QByteArray(view, static_cast<qsizetype>(view_length))).object();
    const QString state = response[QStringLiteral("state")].toString();
    const QJsonObject metrics = response[QStringLiteral("metrics")].toObject();

    views.duration->clear();
    views.size->clear();
    if (state == QLatin1String("ok")) {
        views.status->setText(QCoreApplication::translate("ResponseView", "%1 %2")
                                  .arg(response[QStringLiteral("status")].toInt())
                                  .arg(response[QStringLiteral("reason")].toString()));
        views.duration->setText(formatDuration(metrics[QStringLiteral("total_us")].toInteger()));
        views.size->setText(formatSize(metrics[QStringLiteral("response_body_decoded_bytes")].toInteger()));
    } else if (state == QLatin1String("cancelled")) {
        views.status->setText(QCoreApplication::translate("ResponseView", "Request cancelled"));
    } else {
        views.status->setText(QCoreApplication::translate("ResponseView", "Error: %1")
                                  .arg(response[QStringLiteral("error")].toString()));
    }

    const QString notice = response[QStringLiteral("notice")].toString();
    views.notice->setText(notice);
    views.notice->setVisible(!notice.isEmpty());

    // The old body is removed before the language changes, so that it is not
    // highlighted again.
    ++views.loadGeneration;
    views.responseBody->clear();
    views.originalBody = QByteArray(body, static_cast<qsizetype>(body_length));
    views.prettyBody = QByteArray(pretty_body, static_cast<qsizetype>(pretty_body_length));
    views.pretty->setEnabled(!views.prettyBody.isEmpty());
    views.highlighter->setLanguage(languageFromName(response[QStringLiteral("language")].toString()));
    showBody();

    views.treeModel->setTree(tree_handle);
    views.path->clear();
    views.bodyTabs->setTabEnabled(treeTab, tree_handle != 0);
    if (tree_handle == 0) {
        views.bodyTabs->setCurrentIndex(rawTab);
    }

    QList<QStringList> headerRows;
    for (const QJsonValue &header : response[QStringLiteral("headers")].toArray()) {
        const QJsonObject entry = header.toObject();
        headerRows.append({entry[QStringLiteral("name")].toString(), entry[QStringLiteral("value")].toString()});
    }
    setRows(views.responseHeaders, headerRows);
    setRows(views.metrics, state == QLatin1String("ok") ? metricRows(metrics) : QList<QStringList>());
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

void bridge_show_request(const char *data, size_t length) {
    const QJsonObject request = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    views.loadingRequest = true;
    views.requestLoaded = !request[QStringLiteral("id")].toString().isEmpty();
    views.editor->setEnabled(views.requestLoaded);
    views.method->setEditText(request[QStringLiteral("method")].toString());
    views.url->setText(request[QStringLiteral("url")].toString());
    setEditorRows(views.query, request[QStringLiteral("query")].toArray());
    setEditorRows(views.headers, request[QStringLiteral("headers")].toArray());
    views.requestBody->setPlainText(request[QStringLiteral("body")].toString());
    const bool bodyEditable = request[QStringLiteral("body_editable")].toBool();
    views.requestBody->setReadOnly(!bodyEditable);
    views.requestBody->setPlaceholderText(bodyEditable || !views.requestLoaded
                                              ? QString()
                                              : QCoreApplication::translate("RequestEditor", "This body type cannot be edited yet."));
    views.loadingRequest = false;
    const QByteArray name = request[QStringLiteral("name")].toString().toUtf8();
    bridge_set_request_title(name.constData(), static_cast<size_t>(name.size()), request[QStringLiteral("modified")].toBool());
    updateActions();
}

void bridge_set_request_title(const char *name, size_t length, int modified) {
    const QString text = QString::fromUtf8(name, static_cast<qsizetype>(length));
    views.requestTitle->setText(modified ? QCoreApplication::translate("RequestEditor", "%1 • modified").arg(text) : text);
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
    return views.loading;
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
