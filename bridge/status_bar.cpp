#include "bridge_internal.h"
#include "response_view.h"

#include <QCoreApplication>
#include <QLabel>
#include <QLocale>
#include <QMainWindow>
#include <QPaintEvent>
#include <QPainter>
#include <QPalette>
#include <QStatusBar>
#include <QTimer>

#if defined(Q_OS_LINUX)
#include <cstdio>
#include <unistd.h>
#elif defined(Q_OS_MACOS)
#include <mach/mach.h>
#endif

namespace bridge_internal {

namespace {

// memoryInterval is the time in milliseconds between two updates of the
// resident memory (PLAT-019).
constexpr int memoryInterval = 2000;

constexpr qint64 mebibyte = 1024 * 1024;

// lightening is how much lighter the background of the status bar is than
// the window color, as HSL lightness from 0 to 1, so that it stands out
// alike in the dark and the light appearance.
constexpr qreal lightening = 0.06;

// StatusBar is the status bar of the main window. Its background is slightly
// lighter than the window color behind the columns, so that it stands out
// from them. The color is taken from the palette whenever the bar is painted,
// so that it follows a change of the appearance.
class StatusBar : public QStatusBar {
protected:
    void paintEvent(QPaintEvent *event) override {
        // Gray has no hue, reported as -1.
        const QColor window = palette().color(QPalette::Window).toHsl();
        const QColor background = QColor::fromHslF(qMax(0.0f, window.hslHueF()), window.hslSaturationF(), qMin(1.0, window.lightnessF() + lightening));
        QPainter painter(this);
        painter.fillRect(event->rect(), background);
        painter.end();
        QStatusBar::paintEvent(event);
    }
};

// mebibytes formats bytes as MiB with decimals digits after the point.
QString mebibytes(qint64 bytes, int decimals) {
    return QLocale().toString(static_cast<double>(bytes) / mebibyte, 'f', decimals);
}

// residentMemory stores the resident memory of the process in bytes and
// reports whether the platform reports it.
bool residentMemory(qint64 *bytes) {
#if defined(Q_OS_LINUX)
    // The second field of statm is the number of resident pages.
    std::FILE *file = std::fopen("/proc/self/statm", "r");
    if (file == nullptr) {
        return false;
    }
    long size = 0;
    long resident = 0;
    const int fields = std::fscanf(file, "%ld %ld", &size, &resident);
    std::fclose(file);
    const long page = sysconf(_SC_PAGESIZE);
    if (fields != 2 || page <= 0) {
        return false;
    }
    *bytes = static_cast<qint64>(resident) * page;
    return true;
#elif defined(Q_OS_MACOS)
    mach_task_basic_info_data_t info;
    mach_msg_type_number_t count = MACH_TASK_BASIC_INFO_COUNT;
    if (task_info(mach_task_self(), MACH_TASK_BASIC_INFO, reinterpret_cast<task_info_t>(&info), &count) != KERN_SUCCESS) {
        return false;
    }
    *bytes = static_cast<qint64>(info.resident_size);
    return true;
#else
    (void)bytes;
    return false;
#endif
}

// updateMemoryStatus shows the resident memory of the process, or hides its
// indicator where the platform does not report it (PLAT-019).
void updateMemoryStatus() {
    qint64 bytes = 0;
    if (!residentMemory(&bytes)) {
        views.memoryStatus->hide();
        return;
    }
    views.memoryStatus->setText(QCoreApplication::translate("StatusBar", "Memory: %1 MiB").arg(mebibytes(bytes, 0)));
    views.memoryStatus->show();
}

// addIndicator adds an indicator to the right part of the status bar of
// window, so that temporary messages on its left do not hide it. Further
// indicators are added the same way (PLAT-017).
QLabel *addIndicator(QMainWindow *window) {
    auto *indicator = new QLabel();
    window->statusBar()->addPermanentWidget(indicator);
    return indicator;
}

} // namespace

// createStatusBar creates the status bar of window along its whole width
// below the three columns, with its indicators (PLAT-017).
void createStatusBar(QMainWindow *window) {
    window->setStatusBar(new StatusBar());
    // The status bar shows permanently that TLS verification is disabled in
    // the active environment, while it is (HTTP-013).
    views.insecureIndicator = addIndicator(window);
    views.insecureIndicator->setText(QCoreApplication::translate("MainWindow", "TLS verification disabled"));
    views.insecureIndicator->setToolTip(QCoreApplication::translate("MainWindow", "The active environment accepts any server certificate."));
    QPalette insecurePalette;
    insecurePalette.setColor(QPalette::WindowText, errorColor());
    views.insecureIndicator->setPalette(insecurePalette);
    views.insecureIndicator->hide();
    views.responseStatus = addIndicator(window);
    views.memoryStatus = addIndicator(window);
    updateResponseStatus();
    updateMemoryStatus();
    if (views.memoryStatus->isHidden()) {
        return;
    }
    auto *timer = new QTimer(window->statusBar());
    QObject::connect(timer, &QTimer::timeout, timer, updateMemoryStatus);
    timer->start(memoryInterval);
}

// updateResponseStatus shows the number of retained response views and the
// total size of their displayed text against the configured size. The
// response cache calls it whenever it changes (PLAT-018).
void updateResponseStatus() {
    if (views.responseStatus == nullptr || views.responseView == nullptr) {
        return;
    }
    const ResponseView *view = views.responseView;
    views.responseStatus->setText(QCoreApplication::translate("StatusBar", "Responses: %1 kept, %2 / %3 MiB")
                                      .arg(view->cacheCount())
                                      .arg(mebibytes(view->cacheSize(), 1), mebibytes(view->cacheLimit(), 0)));
}

} // namespace bridge_internal
