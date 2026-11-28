#include "bridge.h"
#include "_cgo_export.h"

#include <QApplication>
#include <QCoreApplication>
#include <QMainWindow>
#include <QMetaObject>
#include <QThread>

namespace {

// QApplication keeps references to argc and argv for its whole lifetime.
int argCount = 1;
char appName[] = "alviss";
char *argValues[] = {appName, nullptr};

// Both objects live until the process exits.
QApplication *application = nullptr;
QMainWindow *mainWindow = nullptr;

}

void bridge_init(void) {
    application = new QApplication(argCount, argValues);
}

void bridge_show_main_window(void) {
    mainWindow = new QMainWindow();
    mainWindow->setWindowTitle(QCoreApplication::translate("MainWindow", "Alviss"));
    mainWindow->resize(800, 600);
    mainWindow->show();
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
