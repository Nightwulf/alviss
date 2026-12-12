#include "bridge.h"
#include "_cgo_export.h"
#include "bridge_internal.h"
#include "elided_label.h"
#include "template_edit.h"
#include "auth_editor.h"

#include <QAbstractItemModel>
#include <QAction>
#include <QCheckBox>
#include <QComboBox>
#include <QCoreApplication>
#include <QFontDatabase>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QMenu>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QStackedWidget>
#include <QTabWidget>
#include <QTableWidget>
#include <QTextBlock>
#include <QTextCursor>
#include <QTextLayout>
#include <QVBoxLayout>
#include <QWidget>

namespace bridge_internal {

namespace {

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

} // namespace

void requestSend() {
    if (!views.requestLoaded || views.sending) {
        return;
    }
    QByteArray data = editorState();
    bridgeSendRequested(data.data(), static_cast<size_t>(data.size()));
}

namespace {

void editorChanged() {
    if (views.loadingRequest || !views.requestLoaded) {
        return;
    }
    QByteArray data = editorState();
    bridgeEditorChanged(data.data(), static_cast<size_t>(data.size()));
}

} // namespace

void watchTable(QTableWidget *table, void (*changed)()) {
    QObject::connect(table->model(), &QAbstractItemModel::dataChanged, table, changed);
    QObject::connect(table->model(), &QAbstractItemModel::rowsRemoved, table, changed);
    QObject::connect(table->model(), &QAbstractItemModel::rowsInserted, table, changed);
}

namespace {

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

} // namespace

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

namespace {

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

} // namespace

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
    tabs->addTab(scrollable(views.requestAuth), QCoreApplication::translate("RequestEditor", "Auth"));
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

} // namespace bridge_internal

using namespace bridge_internal;

int bridge_body_menu(int position, int trigger) {
    QTextCursor cursor(views.requestBody->document());
    cursor.setPosition(position);
    return menuEntry(views.requestBody->contextMenu(views.requestBody->cursorRect(cursor).center()), trigger);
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

void bridge_click_warn_before_execute(void) {
    views.warnBeforeExecute->click();
}

int bridge_composed_url_marked(void) {
    return fieldMarked(views.composedURL) && views.composedURL->toolTip() != composedURLToolTip();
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
