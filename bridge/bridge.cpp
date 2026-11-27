#include "bridge.h"

#include <QApplication>
#include <QMainWindow>

namespace {

// QApplication keeps references to argc and argv for its whole lifetime.
int argCount = 1;
char appName[] = "alviss";
char *argValues[] = {appName, nullptr};

}

int bridge_run(void) {
    QApplication application(argCount, argValues);
    QMainWindow window;
    window.resize(800, 600);
    window.show();
    return application.exec();
}
