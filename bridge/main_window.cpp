#include "bridge.h"
#include "_cgo_export.h"
#include "bridge_internal.h"
#include "elided_label.h"
#include "response_view.h"

#include <QAction>
#include <QApplication>
#include <QCheckBox>
#include <QCloseEvent>
#include <QComboBox>
#include <QCoreApplication>
#include <QDialog>
#include <QDialogButtonBox>
#include <QElapsedTimer>
#include <QFileDialog>
#include <QFileInfo>
#include <QFormLayout>
#include <QHBoxLayout>
#include <QInputDialog>
#include <QIntValidator>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QMainWindow>
#include <QMenu>
#include <QMenuBar>
#include <QMessageBox>
#include <QMetaObject>
#include <QMouseEvent>
#include <QPaintEvent>
#include <QPainter>
#include <QPixmap>
#include <QPointer>
#include <QPushButton>
#include <QSpinBox>
#include <QSplitter>
#include <QStackedWidget>
#include <QStandardItemModel>
#include <QStatusBar>
#include <QTimer>
#include <QTreeView>
#include <QTreeWidget>
#include <QVBoxLayout>
#include <QWidget>

#include <functional>
#include <iterator>

namespace bridge_internal {

namespace {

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
} // namespace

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

namespace {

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

} // namespace

QString askName(const QString &title, const QString &label, const QString &initial) {
    bool accepted = false;
    const QString name = QInputDialog::getText(mainWindow, title, label, QLineEdit::Normal, initial, &accepted).trimmed();
    return accepted ? name : QString();
}

namespace {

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

// createEditorColumn creates the middle column, which shows the editor of
// the selected request, API or chain below its title.
QWidget *createEditorColumn() {
    auto *column = new QWidget();
    auto *layout = new QVBoxLayout(column);
    // Like the other columns, without margins, so that their edges align.
    layout->setContentsMargins(0, 0, 0, 0);
    views.editorTitle = new ElidedLabel(1);
    QFont titleFont = views.editorTitle->font();
    titleFont.setBold(true);
    views.editorTitle->setFont(titleFont);
    // The title lies in the top band, level with the environment selector
    // (PLAT-020).
    auto *titleRow = new QHBoxLayout();
    titleRow->addWidget(views.editorTitle, 1, Qt::AlignVCenter);
    layout->addWidget(createBand(titleRow));
    views.editors = new QStackedWidget();
    views.editors->addWidget(createRequestEditor());
    views.editors->addWidget(createAPIEditor());
    views.editors->addWidget(createChainEditor());
    layout->addWidget(views.editors);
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

QMainWindow *createMainWindow(int width, int height) {
    // The response view created with the columns reports its cache before
    // the status bar of this window exists.
    views.responseStatus = nullptr;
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
    createStatusBar(window);
    window->resize(width, height);
    views.editor->setEnabled(false);
    createMenus(window);
    return window;
}

} // namespace

} // namespace bridge_internal

using namespace bridge_internal;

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
    // A plain input field for whole MiB from 1 to 1024 (RSP-036).
    auto *cacheLimit = new QLineEdit(QString::number(settings[QStringLiteral("response_cache_mib")].toInt()));
    cacheLimit->setObjectName(QStringLiteral("response_cache"));
    cacheLimit->setValidator(new QIntValidator(1, 1024, cacheLimit));
    cacheLimit->setMaximumWidth(cacheLimit->fontMetrics().averageCharWidth() * 8);
    cacheLimit->setToolTip(QCoreApplication::translate("Preferences", "Responses shown before are shown again at once while their texts together stay below this size. 1 to 1024 MiB."));
    auto *cacheLine = new QHBoxLayout();
    cacheLine->addWidget(cacheLimit);
    cacheLine->addWidget(new QLabel(QCoreApplication::translate("Preferences", "MiB")));
    cacheLine->addStretch();
    form->addRow(QCoreApplication::translate("Preferences", "Keep shown responses up to:"), cacheLine);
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
    // OK is enabled only for valid sizes.
    const auto validate = [buttons, highlight, cacheLimit]() {
        buttons->button(QDialogButtonBox::Ok)->setEnabled(highlight->hasAcceptableInput() && cacheLimit->hasAcceptableInput());
    };
    QObject::connect(highlight, &QLineEdit::textChanged, dialog, validate);
    QObject::connect(cacheLimit, &QLineEdit::textChanged, dialog, validate);
    QObject::connect(buttons, &QDialogButtonBox::accepted, dialog, [dialog, appearance, store, lock, limit, splashScreen, logLevel, highlight, cacheLimit]() {
        QJsonObject state;
        state[QStringLiteral("appearance")] = appearance->currentData().toString();
        state[QStringLiteral("secret_store")] = store->currentData().toString();
        state[QStringLiteral("vault_lock_minutes")] = lock->value();
        state[QStringLiteral("display_limit_mib")] = limit->value();
        state[QStringLiteral("show_splash")] = splashScreen->isChecked();
        state[QStringLiteral("log_level")] = logLevel->currentData().toString();
        state[QStringLiteral("highlight_limit_mib")] = highlight->text().toInt();
        state[QStringLiteral("response_cache_mib")] = cacheLimit->text().toInt();
        sendCommand({{"command", "preferences"}, {"state", state}});
        dialog->accept();
    });
    QObject::connect(buttons, &QDialogButtonBox::rejected, dialog, &QDialog::reject);
    dialog->open();
}

void bridge_set_highlight_limit(int64_t limit) {
    // Kept documents are highlighted according to the old size (RSP-036).
    if (limit != highlightLimit && views.responseView != nullptr) {
        views.responseView->clearCache();
    }
    highlightLimit = limit;
    // The response shown follows the new limit at once (RSP-034).
    if (views.responseView != nullptr) {
        views.responseView->applyHighlightLimit();
    }
    if (views.requestBody != nullptr) {
        updateBodyLanguage();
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

void bridge_measure_bands(int *positions, int count) {
    mainWindow->layout()->activate();
    for (int idx = 0; idx < count && idx < views.columns->count(); ++idx) {
        // A column wraps its content, whose first item is the band.
        const QLayout *layout = views.columns->widget(idx)->layout()->itemAt(0)->widget()->layout();
        const QWidget *band = layout->itemAt(0)->widget();
        const int top = band->mapTo(mainWindow, QPoint(0, 0)).y();
        positions[3 * idx] = top;
        positions[3 * idx + 1] = top + band->height();
        positions[3 * idx + 2] = -1;
        for (int item = 1; item < layout->count(); ++item) {
            const QWidget *content = layout->itemAt(item)->widget();
            if (content != nullptr && content->isVisible()) {
                positions[3 * idx + 2] = content->mapTo(mainWindow, QPoint(0, 0)).y();
                break;
            }
        }
    }
}

void bridge_status_message(char *text, size_t size) {
    copyText(mainWindow->statusBar()->currentMessage(), text, size);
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

void bridge_set_editor_title(const char *name, size_t length, int modified) {
    const QString text = QString::fromUtf8(name, static_cast<qsizetype>(length));
    views.editorTitle->setText(modified ? QCoreApplication::translate("RequestEditor", "%1 • modified").arg(text) : text);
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
