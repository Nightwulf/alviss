#include "bridge.h"
#include "bridge_internal.h"

#include <QAction>
#include <QComboBox>
#include <QCoreApplication>
#include <QDialog>
#include <QDialogButtonBox>
#include <QFormLayout>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QListWidget>
#include <QMainWindow>
#include <QPalette>
#include <QPushButton>
#include <QStackedWidget>
#include <QStatusBar>
#include <QTreeWidget>
#include <QVBoxLayout>
#include <QWidget>

namespace bridge_internal {

namespace {

// requestName returns the name of the request id of the chain shown.
QString requestName(const QString &id) {
    for (const QJsonValue &value : views.chainRequests) {
        if (value.toObject()[QStringLiteral("id")].toString() == id) {
            return value.toObject()[QStringLiteral("name")].toString();
        }
    }
    return QCoreApplication::translate("ChainEditor", "(removed)");
}

// actionText returns the text of an action below the card of its source
// request, naming its target request.
QString actionText(const QJsonObject &action) {
    const QString text = QCoreApplication::translate("ChainEditor", "    ↓ to %1: %2").arg(requestName(action[QStringLiteral("to")].toString()), action[QStringLiteral("label")].toString());
    return action[QStringLiteral("invalid")].toBool() ? QCoreApplication::translate("ChainEditor", "%1   (invalid: the source no longer comes before the target)").arg(text) : text;
}

// showChainSteps shows the requests of the chain as cards and below each card
// the actions from its response into later requests (CHN-002, CHN-016,
// CHN-018).
void showChainSteps() {
    const QString selected = currentID(views.chainSteps);
    views.chainSteps->clear();
    QFont bold = views.chainSteps->font();
    bold.setBold(true);
    QJsonArray remaining = views.chainActions;
    for (const QJsonValue &value : views.chainRequests) {
        const QJsonObject request = value.toObject();
        const QString id = request[QStringLiteral("id")].toString();
        QString text = QStringLiteral("%1  %2").arg(request[QStringLiteral("method")].toString(), request[QStringLiteral("name")].toString());
        if (request[QStringLiteral("warn")].toBool()) {
            text = QCoreApplication::translate("ChainEditor", "%1   (warn before execute)").arg(text);
        }
        auto *card = new QListWidgetItem(text, views.chainSteps);
        card->setFont(bold);
        card->setBackground(views.chainSteps->palette().color(QPalette::AlternateBase));
        card->setData(Qt::UserRole, QString());
        card->setData(Qt::UserRole + 1, id);
        for (qsizetype idx = 0; idx < remaining.size();) {
            const QJsonObject action = remaining.at(idx).toObject();
            if (action[QStringLiteral("from")].toString() != id) {
                ++idx;
                continue;
            }
            auto *row = new QListWidgetItem(actionText(action), views.chainSteps);
            row->setData(Qt::UserRole, action[QStringLiteral("id")].toString());
            if (action[QStringLiteral("invalid")].toBool()) {
                row->setForeground(errorColor());
            }
            remaining.removeAt(idx);
        }
    }
    // Actions whose source request is no longer in the chain follow at the end.
    for (const QJsonValue &value : remaining) {
        const QJsonObject action = value.toObject();
        auto *row = new QListWidgetItem(actionText(action), views.chainSteps);
        row->setData(Qt::UserRole, action[QStringLiteral("id")].toString());
        row->setForeground(errorColor());
    }
    for (int row = 0; row < views.chainSteps->count(); ++row) {
        if (!selected.isEmpty() && views.chainSteps->item(row)->data(Qt::UserRole).toString() == selected) {
            views.chainSteps->setCurrentRow(row);
        }
    }
}

// selectedAction returns the action selected in the chain editor, or an
// empty object.
QJsonObject selectedAction() {
    const QString id = currentID(views.chainSteps);
    for (const QJsonValue &value : views.chainActions) {
        if (value.toObject()[QStringLiteral("id")].toString() == id && !id.isEmpty()) {
            return value.toObject();
        }
    }
    return {};
}

// showActionDialog opens the dialog editing action, or a new action from the
// request selected in the chain editor if action is empty (CHN-003).
void showActionDialog(const QJsonObject &action) {
    if (views.chainRequests.size() < 2) {
        const QByteArray text = QCoreApplication::translate("ChainEditor", "An action needs two requests in the chain.").toUtf8();
        bridge_show_message(text.constData(), static_cast<size_t>(text.size()));
        return;
    }
    delete views.actionDialog;
    auto *dialog = new QDialog(mainWindow);
    views.actionDialog = dialog;
    dialog->setWindowTitle(action.isEmpty() ? QCoreApplication::translate("ChainEditor", "New action") : QCoreApplication::translate("ChainEditor", "Edit action"));
    auto *form = new QFormLayout(dialog);
    auto *from = new QComboBox();
    from->setObjectName(QStringLiteral("from"));
    auto *to = new QComboBox();
    to->setObjectName(QStringLiteral("to"));
    for (qsizetype idx = 0; idx + 1 < views.chainRequests.size(); ++idx) {
        const QJsonObject request = views.chainRequests.at(idx).toObject();
        from->addItem(request[QStringLiteral("name")].toString(), request[QStringLiteral("id")].toString());
    }
    // The target is a later request of the chain (CHN-016).
    const auto updateTargets = [from, to](const QString &selected) {
        to->clear();
        for (qsizetype idx = from->currentIndex() + 1; idx < views.chainRequests.size(); ++idx) {
            const QJsonObject request = views.chainRequests.at(idx).toObject();
            to->addItem(request[QStringLiteral("name")].toString(), request[QStringLiteral("id")].toString());
        }
        to->setCurrentIndex(qMax(0, to->findData(selected)));
    };
    QString fromID = action[QStringLiteral("from")].toString();
    if (fromID.isEmpty()) {
        const QListWidgetItem *card = views.chainSteps->currentItem();
        fromID = card != nullptr ? card->data(Qt::UserRole + 1).toString() : QString();
    }
    from->setCurrentIndex(qMax(0, from->findData(fromID)));
    updateTargets(action[QStringLiteral("to")].toString());
    QObject::connect(from, QOverload<int>::of(&QComboBox::currentIndexChanged), dialog, [updateTargets, to]() { updateTargets(to->currentData().toString()); });
    auto *source = new QComboBox();
    source->setObjectName(QStringLiteral("source"));
    source->addItem(QCoreApplication::translate("ChainEditor", "Body (JSONPath)"), QStringLiteral("body"));
    source->addItem(QCoreApplication::translate("ChainEditor", "Header"), QStringLiteral("header"));
    source->addItem(QCoreApplication::translate("ChainEditor", "Status"), QStringLiteral("status"));
    source->setCurrentIndex(qMax(0, source->findData(action[QStringLiteral("source")].toString())));
    auto *sourceExpression = new QLineEdit(action[QStringLiteral("source_expression")].toString());
    sourceExpression->setObjectName(QStringLiteral("source_expression"));
    sourceExpression->setPlaceholderText(QCoreApplication::translate("ChainEditor", "$.items[0].id or a header name"));
    auto *target = new QComboBox();
    target->setObjectName(QStringLiteral("target"));
    target->addItem(QCoreApplication::translate("ChainEditor", "Body (JSONPath)"), QStringLiteral("body"));
    target->addItem(QCoreApplication::translate("ChainEditor", "Query parameter"), QStringLiteral("query"));
    target->addItem(QCoreApplication::translate("ChainEditor", "Header"), QStringLiteral("header"));
    target->setCurrentIndex(qMax(0, target->findData(action[QStringLiteral("target")].toString())));
    auto *targetExpression = new QLineEdit(action[QStringLiteral("target_expression")].toString());
    targetExpression->setObjectName(QStringLiteral("target_expression"));
    targetExpression->setPlaceholderText(QCoreApplication::translate("ChainEditor", "$.id or a name"));
    auto *valueTemplate = new QLineEdit(action[QStringLiteral("template")].toString());
    valueTemplate->setObjectName(QStringLiteral("template"));
    valueTemplate->setPlaceholderText(QCoreApplication::translate("ChainEditor", "Optional, for example Bearer {{value}}"));
    const auto updateSource = [source, sourceExpression]() { sourceExpression->setEnabled(source->currentData().toString() != QLatin1String("status")); };
    QObject::connect(source, QOverload<int>::of(&QComboBox::currentIndexChanged), dialog, updateSource);
    updateSource();
    form->addRow(QCoreApplication::translate("ChainEditor", "From:"), from);
    form->addRow(QCoreApplication::translate("ChainEditor", "To:"), to);
    form->addRow(QCoreApplication::translate("ChainEditor", "Source:"), source);
    form->addRow(QString(), sourceExpression);
    form->addRow(QCoreApplication::translate("ChainEditor", "Target:"), target);
    form->addRow(QString(), targetExpression);
    form->addRow(QCoreApplication::translate("ChainEditor", "Value template:"), valueTemplate);
    views.actionProblem = new QLabel();
    views.actionProblem->setWordWrap(true);
    QPalette palette;
    palette.setColor(QPalette::WindowText, errorColor());
    views.actionProblem->setPalette(palette);
    views.actionProblem->hide();
    form->addRow(views.actionProblem);
    auto *buttons = new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel);
    form->addRow(buttons);
    const QString actionID = action[QStringLiteral("id")].toString();
    QObject::connect(buttons, &QDialogButtonBox::accepted, dialog, [=]() {
        QJsonObject state;
        state[QStringLiteral("from")] = from->currentData().toString();
        state[QStringLiteral("to")] = to->currentData().toString();
        state[QStringLiteral("source")] = source->currentData().toString();
        state[QStringLiteral("source_expression")] = sourceExpression->text().trimmed();
        state[QStringLiteral("target")] = target->currentData().toString();
        state[QStringLiteral("target_expression")] = targetExpression->text().trimmed();
        state[QStringLiteral("template")] = valueTemplate->text();
        sendCommand({{"command", "set_action"}, {"id", views.chainID}, {"action", actionID}, {"state", state}});
    });
    QObject::connect(buttons, &QDialogButtonBox::rejected, dialog, &QDialog::reject);
    QObject::connect(dialog, &QDialog::finished, dialog, &QObject::deleteLater);
    dialog->show();
}

} // namespace

QWidget *createChainEditor() {
    auto *editor = new QWidget();
    auto *layout = new QVBoxLayout(editor);
    layout->setContentsMargins(0, 0, 0, 0);
    views.chainSteps = new QListWidget();
    views.chainSteps->setSpacing(2);
    layout->addWidget(views.chainSteps, 1);
    views.runChainButton = new QPushButton(QCoreApplication::translate("ChainEditor", "Run chain"));
    QObject::connect(views.runChainButton, &QPushButton::clicked, editor, []() { sendCommand({{"command", "run_chain"}, {"id", views.chainID}}); });
    auto *runLine = new QHBoxLayout();
    runLine->addWidget(views.runChainButton);
    runLine->addStretch();
    layout->insertLayout(0, runLine);
    auto *buttons = new QHBoxLayout();
    views.addAction = new QPushButton(QCoreApplication::translate("ChainEditor", "Add action…"));
    views.editAction = new QPushButton(QCoreApplication::translate("ChainEditor", "Edit action…"));
    views.deleteAction = new QPushButton(QCoreApplication::translate("ChainEditor", "Delete action"));
    buttons->addWidget(views.addAction);
    buttons->addWidget(views.editAction);
    buttons->addWidget(views.deleteAction);
    buttons->addStretch();
    layout->addLayout(buttons);
    const auto updateButtons = []() {
        const bool action = !selectedAction().isEmpty();
        views.editAction->setEnabled(action);
        views.deleteAction->setEnabled(action);
    };
    QObject::connect(views.chainSteps, &QListWidget::currentRowChanged, editor, updateButtons);
    QObject::connect(views.addAction, &QPushButton::clicked, editor, []() { showActionDialog({}); });
    QObject::connect(views.editAction, &QPushButton::clicked, editor, []() { showActionDialog(selectedAction()); });
    QObject::connect(views.chainSteps, &QListWidget::itemDoubleClicked, editor, []() {
        if (const QJsonObject action = selectedAction(); !action.isEmpty()) {
            showActionDialog(action);
        }
    });
    QObject::connect(views.deleteAction, &QPushButton::clicked, editor, []() {
        if (const QJsonObject action = selectedAction(); !action.isEmpty()) {
            sendCommand({{"command", "delete_action"}, {"id", views.chainID}, {"action", action[QStringLiteral("id")].toString()}});
        }
    });
    return editor;
}

} // namespace bridge_internal

using namespace bridge_internal;

int bridge_chain_steps(char *text, size_t size) {
    QStringList steps;
    for (int row = 0; row < views.chainSteps->count(); ++row) {
        steps.append(views.chainSteps->item(row)->text());
    }
    copyText(steps.join(QLatin1Char('\n')), text, size);
    return views.chainSteps->count();
}

void bridge_select_chain_step(int row) {
    views.chainSteps->setCurrentRow(row);
}

int bridge_click_chain_button(int button) {
    QPushButton *buttons[] = {views.addAction, views.editAction, views.deleteAction};
    if (!buttons[button]->isEnabled()) {
        return 0;
    }
    buttons[button]->click();
    return 1;
}

void bridge_fill_action_dialog(const char *data, size_t length) {
    const QJsonObject state = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    for (const QString &key : state.keys()) {
        if (auto *combo = views.actionDialog->findChild<QComboBox *>(key)) {
            const int index = combo->findData(state[key].toString());
            combo->setCurrentIndex(index >= 0 ? index : state[key].toInt());
        } else if (auto *edit = views.actionDialog->findChild<QLineEdit *>(key)) {
            edit->setText(state[key].toString());
        }
    }
}

int bridge_action_dialog(char *problem, size_t size, int accept) {
    if (views.actionDialog == nullptr || !views.actionDialog->isVisible()) {
        copyText(QString(), problem, size);
        return 0;
    }
    if (accept) {
        views.actionDialog->findChild<QDialogButtonBox *>()->button(QDialogButtonBox::Ok)->click();
        if (views.actionDialog == nullptr || !views.actionDialog->isVisible()) {
            copyText(QString(), problem, size);
            return 0;
        }
    }
    copyText(views.actionProblem->isHidden() ? QString() : views.actionProblem->text(), problem, size);
    return 1;
}

int bridge_chain_run_state(char *text, size_t size) {
    QStringList lines;
    for (int row = 0; row < views.runList->topLevelItemCount(); ++row) {
        const QTreeWidgetItem *item = views.runList->topLevelItem(row);
        QStringList columns;
        for (int column = 0; column < 4; ++column) {
            columns.append(item->text(column));
        }
        lines.append(columns.join(QStringLiteral(" | ")) + (item == views.runList->currentItem() ? QStringLiteral(" *") : QString()));
    }
    lines.append(QStringLiteral("reason: ") + views.runReason->text());
    lines.append(QStringLiteral("restart: ") + (views.restartRun->isHidden() ? QString() : views.restartRun->text()));
    copyText(lines.join(QLatin1Char('\n')), text, size);
    return !views.runPanel->isHidden();
}

void bridge_click_run(int target) {
    switch (target) {
    case 0:
        views.runChainButton->click();
        break;
    case 1:
        views.restartRun->click();
        break;
    default:
        actions.runChain->trigger();
    }
}

void bridge_select_run_row(int row) {
    views.runList->setCurrentItem(views.runList->topLevelItem(row));
}

int bridge_run_chain_enabled(void) {
    return actions.runChain->isEnabled();
}

void bridge_close_action_dialog(void) {
    if (views.actionDialog != nullptr) {
        views.actionDialog->reject();
    }
}

void bridge_show_chain(const char *data, size_t length) {
    const QJsonObject group = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    views.loadingChain = true;
    views.requestLoaded = false;
    views.chainID = group[QStringLiteral("id")].toString();
    views.chainRequests = group[QStringLiteral("requests")].toArray();
    views.chainActions = group[QStringLiteral("actions")].toArray();
    showChainSteps();
    views.editAction->setEnabled(!selectedAction().isEmpty());
    views.deleteAction->setEnabled(!selectedAction().isEmpty());
    views.loadingChain = false;
    views.editors->setCurrentIndex(chainPage);
    const QByteArray name = group[QStringLiteral("name")].toString().toUtf8();
    bridge_set_editor_title(name.constData(), static_cast<size_t>(name.size()), group[QStringLiteral("modified")].toBool());
    updateActions();
}

void bridge_set_chain_run(const char *data, size_t length) {
    const QJsonObject run = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    const QJsonArray entries = run[QStringLiteral("entries")].toArray();
    views.runPanel->setVisible(!entries.isEmpty());
    views.runChain = run[QStringLiteral("chain")].toString();
    views.loadingRun = true;
    views.runList->clear();
    QString reason;
    for (const QJsonValue &value : entries) {
        const QJsonObject entry = value.toObject();
        const QString state = entry[QStringLiteral("state")].toString();
        QString stateText = QCoreApplication::translate("ChainRun", "Waiting");
        if (state == QLatin1String("running")) {
            stateText = QCoreApplication::translate("ChainRun", "Running…");
        } else if (state == QLatin1String("done")) {
            stateText = QCoreApplication::translate("ChainRun", "Done");
        } else if (state == QLatin1String("failed")) {
            stateText = QCoreApplication::translate("ChainRun", "Failed");
            reason = entry[QStringLiteral("reason")].toString();
        }
        const int status = entry[QStringLiteral("status")].toInt();
        const qint64 duration = entry[QStringLiteral("duration_us")].toInteger();
        auto *item = new QTreeWidgetItem(views.runList, {entry[QStringLiteral("name")].toString(), stateText,
                                                         status > 0 ? QString::number(status) : QString(), duration > 0 ? formatDuration(duration) : QString()});
        if (state == QLatin1String("failed")) {
            item->setForeground(1, errorColor());
        }
    }
    if (QTreeWidgetItem *selected = views.runList->topLevelItem(run[QStringLiteral("selected")].toInt())) {
        views.runList->setCurrentItem(selected);
    }
    views.loadingRun = false;
    views.runReason->setText(reason);
    views.runReason->setToolTip(reason);
    const QString restart = run[QStringLiteral("restart")].toString();
    views.restartRun->setText(QCoreApplication::translate("ChainRun", "Restart from %1").arg(restart));
    views.restartRun->setVisible(!restart.isEmpty());
}

void bridge_set_action_pending(const char *text, size_t length) {
    const QString message = QString::fromUtf8(text, static_cast<qsizetype>(length));
    if (message.isEmpty()) {
        mainWindow->statusBar()->clearMessage();
    } else {
        mainWindow->statusBar()->showMessage(message);
    }
}

void bridge_set_action_problem(const char *problem, size_t length) {
    if (views.actionDialog == nullptr) {
        return;
    }
    const QString text = QString::fromUtf8(problem, static_cast<qsizetype>(length));
    if (text.isEmpty()) {
        views.actionDialog->accept();
        return;
    }
    views.actionProblem->setText(text);
    views.actionProblem->show();
}
