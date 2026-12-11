#include "bridge.h"
#include "_cgo_export.h"
#include "bridge_internal.h"
#include "elided_label.h"
#include "response_view.h"

#include <QAction>
#include <QApplication>
#include <QCheckBox>
#include <QComboBox>
#include <QCoreApplication>
#include <QDateTime>
#include <QDialog>
#include <QElapsedTimer>
#include <QFileDialog>
#include <QFontDatabase>
#include <QHBoxLayout>
#include <QInputMethodEvent>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QLocale>
#include <QMainWindow>
#include <QMenu>
#include <QMouseEvent>
#include <QPaintEvent>
#include <QPainter>
#include <QPalette>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QSignalBlocker>
#include <QTabWidget>
#include <QTableWidget>
#include <QTextBlock>
#include <QTextCharFormat>
#include <QTextCursor>
#include <QTimer>
#include <QToolButton>
#include <QTreeWidget>
#include <QVBoxLayout>
#include <QWidget>

#include <cstdlib>
#include <cstring>
#include <unordered_set>
#include <vector>

namespace bridge_internal {

// highlightLimit is set in the preferences (RSP-003).
qint64 highlightLimit = 2 * 1024 * 1024;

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

namespace {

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

} // namespace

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

namespace {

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

} // namespace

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

namespace {

// sendingOverlayDelay is how long a send operation runs before the overlay
// appears; a counter shown for a moment only could not be read.
constexpr int sendingOverlayDelay = 2000;

} // namespace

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

namespace {

// responseCacheLimit is the size of the kept documents of responses, set
// before the response view may exist (RSP-036).
qint64 responseCacheLimit = 32 * 1024 * 1024;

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
    views.responseView->setCacheLimit(responseCacheLimit);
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

} // namespace

QString formatDuration(qint64 microseconds) {
    return QCoreApplication::translate("ResponseView", "%1 ms").arg(QLocale().toString(microseconds / 1000.0, 'f', 1));
}

namespace {

QString formatSize(qint64 bytes) {
    return QLocale().formattedDataSize(bytes);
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

} // namespace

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

} // namespace bridge_internal

using namespace bridge_internal;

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

int bridge_response_menu(int line, int column, int trigger) {
    QTextCursor cursor(views.responseView->document()->findBlockByNumber(line));
    cursor.movePosition(QTextCursor::Right, QTextCursor::MoveAnchor, column);
    return menuEntry(views.responseView->contextMenu(views.responseView->cursorRect(cursor).center()), trigger);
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

void bridge_sending_overlay_expire(void) {
    views.sendingOverlay->expire();
}

void bridge_sending_overlay_show_elapsed(int64_t milliseconds) {
    views.sendingOverlay->showElapsed(milliseconds);
}

void bridge_sending_overlay_cancel(void) {
    views.sendingOverlay->clickCancel();
}

void bridge_show_response(const char *view, size_t view_length, uintptr_t source, const char *restore, size_t restore_length, int64_t key) {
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
    if (views.responseView->show(source, languageFromName(response[QStringLiteral("language")].toString()), all, restored, key)) {
        // A document shown again keeps its own view all setting (RSP-035).
        const QSignalBlocker blocker(views.viewAll);
        views.viewAll->setChecked(views.responseView->viewAllEnabled());
    }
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

namespace bridge_internal {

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

} // namespace bridge_internal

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

void bridge_set_response_cache_limit(int64_t limit) {
    responseCacheLimit = limit;
    if (views.responseView != nullptr) {
        views.responseView->setCacheLimit(limit);
    }
}

void bridge_forget_responses(const int64_t *keys, size_t count, int all) {
    if (views.responseView == nullptr) {
        return;
    }
    if (all != 0) {
        views.responseView->clearCache();
        return;
    }
    views.responseView->forget(std::unordered_set<int64_t>(keys, keys + count));
}
