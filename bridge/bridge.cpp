#include "bridge.h"
#include "_cgo_export.h"
#include "bridge_internal.h"
#include "template_edit.h"
#include "response_view.h"

#include <QAbstractItemView>
#include <QApplication>
#include <QJsonDocument>
#include <QJsonObject>
#include <QMainWindow>
#include <QMetaObject>
#include <QPalette>
#include <QPixmap>
#include <QStringDecoder>
#include <QStyleHints>
#include <QThread>

#include <cstdlib>
#include <cstring>
#include <iterator>

namespace bridge_internal {

namespace {

// QApplication keeps references to argc and argv for its whole lifetime.
int argCount = 1;
char appName[] = "alviss";
char *argValues[] = {appName, nullptr};

} // namespace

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

namespace {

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

// Both objects live until the process exits.
QApplication *application = nullptr;
} // namespace

QMainWindow *mainWindow = nullptr;
Views views;
Actions actions;

namespace {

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

} // namespace

void sendCommand(const QJsonObject &command) {
    QByteArray data = QJsonDocument(command).toJson(QJsonDocument::Compact);
    bridgeCommand(data.data(), static_cast<size_t>(data.size()));
}

} // namespace bridge_internal

using namespace bridge_internal;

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
    const QString previous = appearanceMode;
    appearanceMode = QString::fromUtf8(mode, static_cast<qsizetype>(length));
    // Kept documents are highlighted in the old colors (RSP-036).
    if (appearanceMode != previous && views.responseView != nullptr) {
        views.responseView->clearCache();
    }
    applyAppearance();
}

void bridge_set_window_icon(const char *data, size_t length) {
    QPixmap pixmap;
    if (pixmap.loadFromData(reinterpret_cast<const uchar *>(data), static_cast<uint>(length))) {
        QApplication::setWindowIcon(QIcon(pixmap));
    }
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
