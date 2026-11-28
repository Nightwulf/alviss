#include "bridge.h"
#include "_cgo_export.h"

#include <QApplication>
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
#include <QLocale>
#include <QMainWindow>
#include <QMetaObject>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QRegularExpression>
#include <QSplitter>
#include <QStringDecoder>
#include <QSyntaxHighlighter>
#include <QTabWidget>
#include <QTableWidget>
#include <QTextCharFormat>
#include <QThread>
#include <QVBoxLayout>

#include <cstdlib>
#include <cstring>

namespace {

// QApplication keeps references to argc and argv for its whole lifetime.
int argCount = 1;
char appName[] = "alviss";
char *argValues[] = {appName, nullptr};

enum class Language { Text, Json, Xml };

const QColor keyColor(0x3d, 0x7b, 0xd9);
const QColor stringColor(0x2e, 0x9e, 0x5b);
const QColor numberColor(0xc4, 0x7d, 0x1a);
const QColor literalColor(0xa0, 0x5a, 0xd6);
const QColor commentColor(0x88, 0x88, 0x88);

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
        apply(text, literal, literalColor);
        apply(text, number, numberColor);
        apply(text, string, stringColor);
        apply(text, key, keyColor, 1);
    }

    void highlightXml(const QString &text) {
        static const QRegularExpression attribute(QStringLiteral("([A-Za-z_][\\w:.-]*)\\s*="));
        static const QRegularExpression value(QStringLiteral("\"[^\"]*\"|'[^']*'"));
        static const QRegularExpression tag(QStringLiteral("</?[A-Za-z_][\\w:.-]*|<\\?[\\w:.-]*|\\?>|/?>"));
        apply(text, attribute, literalColor, 1);
        apply(text, value, stringColor);
        apply(text, tag, keyColor);
        highlightXmlComments(text);
    }

    void highlightXmlComments(const QString &text) {
        QTextCharFormat format;
        format.setForeground(commentColor);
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

struct Views {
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
    QCheckBox *pretty = nullptr;
    QPlainTextEdit *responseBody = nullptr;
    SyntaxHighlighter *highlighter = nullptr;
    QTableWidget *responseHeaders = nullptr;
    QTableWidget *metrics = nullptr;
    QPlainTextEdit *effectiveRequest = nullptr;
    QString originalBody;
    QString prettyBody;
};

// Both objects live until the process exits.
QApplication *application = nullptr;
QMainWindow *mainWindow = nullptr;
Views views;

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

void addRow(QTableWidget *table) {
    const int row = table->rowCount();
    table->insertRow(row);
    auto *enabled = new QTableWidgetItem();
    enabled->setFlags(Qt::ItemIsUserCheckable | Qt::ItemIsEnabled | Qt::ItemIsSelectable);
    enabled->setCheckState(Qt::Checked);
    table->setItem(row, 0, enabled);
    table->setItem(row, 1, new QTableWidgetItem());
    table->setItem(row, 2, new QTableWidgetItem());
    table->setCurrentCell(row, 1);
    table->editItem(table->item(row, 1));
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
    QObject::connect(add, &QPushButton::clicked, table, [table]() { addRow(table); });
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
        QJsonObject entry;
        entry[QStringLiteral("enabled")] = table->item(row, 0)->checkState() == Qt::Checked;
        entry[QStringLiteral("name")] = table->item(row, 1)->text();
        entry[QStringLiteral("value")] = table->item(row, 2)->text();
        rows.append(entry);
    }
    return rows;
}

void requestSend() {
    if (!views.send->isEnabled()) {
        return;
    }
    QJsonObject state;
    state[QStringLiteral("method")] = views.method->currentText().trimmed();
    state[QStringLiteral("url")] = views.url->text().trimmed();
    state[QStringLiteral("query")] = rowsToJson(views.query);
    state[QStringLiteral("headers")] = rowsToJson(views.headers);
    state[QStringLiteral("body")] = views.requestBody->toPlainText();
    QByteArray data = QJsonDocument(state).toJson(QJsonDocument::Compact);
    bridgeSendRequested(data.data(), static_cast<size_t>(data.size()));
}

QWidget *createRequestEditor() {
    auto *editor = new QWidget();
    auto *layout = new QVBoxLayout(editor);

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

void showBody() {
    const bool pretty = views.pretty->isChecked() && !views.prettyBody.isEmpty();
    views.responseBody->setPlainText(pretty ? views.prettyBody : views.originalBody);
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
    auto *bodyTab = new QWidget();
    auto *bodyLayout = new QVBoxLayout(bodyTab);
    views.pretty = new QCheckBox(QCoreApplication::translate("ResponseView", "Pretty-print"));
    views.pretty->setChecked(true);
    views.pretty->setEnabled(false);
    views.responseBody = new QPlainTextEdit();
    views.responseBody->setReadOnly(true);
    views.responseBody->setFont(QFontDatabase::systemFont(QFontDatabase::FixedFont));
    views.highlighter = new SyntaxHighlighter(views.responseBody->document());
    bodyLayout->addWidget(views.pretty);
    bodyLayout->addWidget(views.responseBody);
    QObject::connect(views.pretty, &QCheckBox::toggled, view, showBody);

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

QWidget *createWorkspacePlaceholder() {
    auto *placeholder = new QLabel(QCoreApplication::translate("MainWindow", "Workspace"));
    placeholder->setAlignment(Qt::AlignCenter);
    placeholder->setEnabled(false);
    return placeholder;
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
    auto *window = new QMainWindow();
    window->setWindowTitle(QCoreApplication::translate("MainWindow", "Alviss"));
    auto *splitter = new QSplitter(Qt::Horizontal);
    splitter->addWidget(new Column(createWorkspacePlaceholder()));
    splitter->addWidget(new Column(createRequestEditor()));
    splitter->addWidget(new Column(createResponseView()));
    // The workspace tree takes a quarter of the width, request and response
    // share the rest equally.
    splitter->setStretchFactor(0, 2);
    splitter->setStretchFactor(1, 3);
    splitter->setStretchFactor(2, 3);
    window->setCentralWidget(splitter);
    window->resize(width, height);
    return window;
}

}

void bridge_init(void) {
    application = new QApplication(argCount, argValues);
}

void bridge_show_main_window(void) {
    mainWindow = createMainWindow(1280, 1024);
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
    views.send->setEnabled(!sending);
    views.cancel->setEnabled(sending);
    if (sending) {
        views.status->setText(QCoreApplication::translate("ResponseView", "Sending…"));
        views.duration->clear();
        views.size->clear();
    }
}

void bridge_show_response(const char *data, size_t length) {
    const QJsonObject response = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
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

    views.originalBody = response[QStringLiteral("body")].toString();
    views.prettyBody = response[QStringLiteral("pretty_body")].toString();
    views.pretty->setEnabled(!views.prettyBody.isEmpty());
    views.highlighter->setLanguage(languageFromName(response[QStringLiteral("language")].toString()));
    showBody();

    QList<QStringList> headerRows;
    for (const QJsonValue &header : response[QStringLiteral("headers")].toArray()) {
        const QJsonObject entry = header.toObject();
        headerRows.append({entry[QStringLiteral("name")].toString(), entry[QStringLiteral("value")].toString()});
    }
    setRows(views.responseHeaders, headerRows);
    setRows(views.metrics, state == QLatin1String("ok") ? metricRows(metrics) : QList<QStringList>());
    views.effectiveRequest->setPlainText(response[QStringLiteral("effective_request")].toString());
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
