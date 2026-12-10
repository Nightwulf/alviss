#include "bridge.h"
#include "bridge_internal.h"

#include <QAction>
#include <QApplication>
#include <QComboBox>
#include <QCoreApplication>
#include <QDropEvent>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QMainWindow>
#include <QMenu>
#include <QPalette>
#include <QStandardItemModel>
#include <QStyle>
#include <QTreeView>
#include <QVBoxLayout>

namespace bridge_internal {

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

namespace {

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

} // namespace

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

} // namespace bridge_internal

using namespace bridge_internal;

int bridge_workspace_actions(void) {
    return (actions.rename->isEnabled() ? 1 : 0) | (actions.duplicate->isEnabled() ? 2 : 0) | (actions.remove->isEnabled() ? 4 : 0);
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
