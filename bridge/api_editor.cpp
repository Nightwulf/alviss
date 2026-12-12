#include "bridge.h"
#include "bridge_internal.h"
#include "template_edit.h"
#include "auth_editor.h"

#include <QAbstractItemModel>
#include <QApplication>
#include <QCheckBox>
#include <QComboBox>
#include <QCoreApplication>
#include <QFormLayout>
#include <QGroupBox>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QKeyEvent>
#include <QLabel>
#include <QLineEdit>
#include <QListWidget>
#include <QMainWindow>
#include <QPalette>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QSignalBlocker>
#include <QSpinBox>
#include <QStackedWidget>
#include <QStyledItemDelegate>
#include <QTabWidget>
#include <QTableWidget>
#include <QVBoxLayout>

#include <cstring>
#include <functional>

namespace bridge_internal {

namespace {

class FocusOutFilter : public QObject {
public:
    FocusOutFilter(QWidget *watched, std::function<void()> entered, std::function<void()> left)
        : QObject(watched), entered(std::move(entered)), left(std::move(left)) {
        watched->installEventFilter(this);
    }

    bool eventFilter(QObject *watched, QEvent *event) override {
        if (event->type() == QEvent::FocusIn) {
            entered();
        } else if (event->type() == QEvent::FocusOut) {
            const Qt::FocusReason reason = static_cast<QFocusEvent *>(event)->reason();
            if (reason != Qt::PopupFocusReason && reason != Qt::ActiveWindowFocusReason) {
                left();
            }
        }
        return QObject::eventFilter(watched, event);
    }

private:
    std::function<void()> entered;
    std::function<void()> left;
};

QString environmentText(const QJsonObject &environment) {
    const QString label = environment[QStringLiteral("label")].toString();
    return environment[QStringLiteral("modified")].toBool() ? QCoreApplication::translate("APIEditor", "%1 •").arg(label) : label;
}

QJsonArray environmentValueRows() {
    QJsonArray values;
    for (int row = 0; row < views.environmentValues->rowCount(); ++row) {
        QJsonObject value;
        value[QStringLiteral("set")] = views.environmentValues->item(row, 0)->checkState() == Qt::Checked;
        value[QStringLiteral("variable")] = views.environmentValues->item(row, 1)->data(Qt::UserRole).toString();
        value[QStringLiteral("name")] = views.environmentValues->item(row, 1)->text();
        value[QStringLiteral("value")] = views.environmentValues->item(row, 2)->text();
        values.append(value);
    }
    return values;
}

constexpr char secretMaskText[] = "••••••••";

// showEnvironmentSecrets fills the table of secret values of the shown
// environment. Values are masked (SEC-010); only revealedSecret is shown with
// revealedValue (SEC-011).
void showEnvironmentSecrets(const QString &revealedValue = QString()) {
    const QJsonObject states = views.secretStates[views.apiEnvironmentID].toObject();
    const QSignalBlocker blocker(views.environmentSecrets);
    views.environmentSecrets->setRowCount(0);
    for (const QJsonValue &value : views.apiSecrets) {
        const QJsonObject declaration = value.toObject();
        const QString id = declaration[QStringLiteral("id")].toString();
        const int row = views.environmentSecrets->rowCount();
        views.environmentSecrets->insertRow(row);
        auto *name = readOnlyItem(declaration[QStringLiteral("name")].toString());
        name->setData(Qt::UserRole, id);
        views.environmentSecrets->setItem(row, 0, name);
        auto *item = new QTableWidgetItem();
        if (id == views.revealedSecret && !revealedValue.isNull()) {
            item->setText(revealedValue);
        } else if (states[id].toBool()) {
            item->setText(QString::fromUtf8(secretMaskText));
        } else {
            item->setText(QCoreApplication::translate("APIEditor", "not set"));
            QFont font = item->font();
            font.setItalic(true);
            item->setFont(font);
            item->setForeground(QApplication::palette().color(QPalette::PlaceholderText));
        }
        views.environmentSecrets->setItem(row, 1, item);
    }
    const bool editable = views.secretsAvailable && !views.apiEnvironmentID.isEmpty();
    views.environmentSecrets->setEnabled(editable);
    views.revealSecret->setEnabled(editable);
    views.clearSecret->setEnabled(editable);
    views.revealSecret->setText(views.revealedSecret.isEmpty() ? QCoreApplication::translate("APIEditor", "Reveal")
                                                               : QCoreApplication::translate("APIEditor", "Hide"));
}

// hideSecret masks a revealed secret value again (SEC-011).
void hideSecret() {
    if (!views.revealedSecret.isEmpty()) {
        views.revealedSecret.clear();
        showEnvironmentSecrets();
    }
}

QString currentSecretID() {
    const int row = views.environmentSecrets->currentRow();
    const QTableWidgetItem *item = row >= 0 ? views.environmentSecrets->item(row, 0) : nullptr;
    return item != nullptr ? item->data(Qt::UserRole).toString() : QString();
}

// SecretDelegate edits secret values without showing them. The value entered
// goes to Go and is never kept in the table.
class SecretDelegate : public QStyledItemDelegate {
public:
    using QStyledItemDelegate::QStyledItemDelegate;

    QWidget *createEditor(QWidget *parent, const QStyleOptionViewItem &, const QModelIndex &) const override {
        auto *edit = new QLineEdit(parent);
        edit->setEchoMode(QLineEdit::Password);
        edit->setPlaceholderText(QCoreApplication::translate("APIEditor", "New value"));
        return edit;
    }

    void setEditorData(QWidget *, const QModelIndex &) const override {}

    void setModelData(QWidget *editor, QAbstractItemModel *, const QModelIndex &index) const override {
        const QString value = static_cast<QLineEdit *>(editor)->text();
        const QTableWidgetItem *name = views.environmentSecrets->item(index.row(), 0);
        if (value.isEmpty() || name == nullptr) {
            return;
        }
        sendCommand({{"command", "set_secret"}, {"id", name->data(Qt::UserRole).toString()},
                     {"environment", views.apiEnvironmentID}, {"value", value}});
    }
};

// showBaseURLProblem marks the base URL field and states problem, or removes
// the mark if problem is empty (ENV-016, ENV-017).
void showBaseURLProblem(const QString &problem) {
    QPalette palette;
    palette.setColor(QPalette::WindowText, errorColor());
    views.environmentBaseURLProblem->setPalette(palette);
    views.environmentBaseURLProblem->setText(problem);
    views.environmentBaseURLProblem->setToolTip(problem);
    views.environmentBaseURLProblem->setHidden(problem.isEmpty());
    markField(views.environmentBaseURL, !problem.isEmpty());
}

// loadEnvironment shows the environment in row of the environment list.
void loadEnvironment(int row) {
    views.loadingAPI = true;
    const QJsonObject environment = row >= 0 && row < views.apiEnvironments.size() ? views.apiEnvironments.at(row).toObject() : QJsonObject();
    const bool base = environment[QStringLiteral("base")].toBool();
    views.apiEnvironmentID = environment[QStringLiteral("id")].toString();
    views.environmentProtected->setChecked(environment[QStringLiteral("protected")].toBool());
    views.environmentProtected->setEnabled(!base && !environment.isEmpty());
    views.environmentBaseURL->setText(environment[QStringLiteral("base_url")].toString());
    views.environmentBaseURL->setEnabled(!environment.isEmpty());
    const QJsonObject tls = environment[QStringLiteral("tls")].toObject();
    views.tlsVerify->setChecked(tls.isEmpty() || tls[QStringLiteral("verify")].toBool());
    QStringList caFiles;
    for (const QJsonValue &value : tls[QStringLiteral("ca_files")].toArray()) {
        caFiles.append(value.toString());
    }
    views.tlsCAFiles->setPlainText(caFiles.join(QLatin1Char('\n')));
    views.tlsCertFile->setText(tls[QStringLiteral("cert_file")].toString());
    views.tlsKeyFile->setText(tls[QStringLiteral("key_file")].toString());
    views.tlsKeySecret->clear();
    views.tlsKeySecret->addItem(QCoreApplication::translate("APIEditor", "None"), QString());
    for (const QJsonValue &value : views.apiSecrets) {
        views.tlsKeySecret->addItem(value.toObject()[QStringLiteral("name")].toString(), value.toObject()[QStringLiteral("id")].toString());
    }
    views.tlsKeySecret->setCurrentIndex(qMax(0, views.tlsKeySecret->findData(tls[QStringLiteral("key_password_secret")].toString())));
    views.tlsInherited->setHidden(base || tls[QStringLiteral("own")].toBool());
    showBaseURLProblem(environment[QStringLiteral("base_url_problem")].toString());
    // The base environment can be renamed but not deleted (ENV-013, ENV-014).
    views.renameEnvironment->setEnabled(!environment.isEmpty());
    views.deleteEnvironment->setEnabled(!base && !environment.isEmpty());
    views.environmentValues->setRowCount(0);
    for (const QJsonValue &value : environment[QStringLiteral("values")].toArray()) {
        const QJsonObject entry = value.toObject();
        const int line = views.environmentValues->rowCount();
        views.environmentValues->insertRow(line);
        views.environmentValues->setItem(line, 0, checkItem(entry[QStringLiteral("set")].toBool()));
        auto *name = readOnlyItem(entry[QStringLiteral("name")].toString());
        name->setData(Qt::UserRole, entry[QStringLiteral("variable")].toString());
        views.environmentValues->setItem(line, 1, name);
        views.environmentValues->setItem(line, 2, new QTableWidgetItem(entry[QStringLiteral("value")].toString()));
    }
    setEditorRows(views.environmentHeaders, environment[QStringLiteral("headers")].toArray());
    views.environmentHeaders->setEnabled(!environment.isEmpty());
    views.revealedSecret.clear();
    showEnvironmentSecrets();
    views.loadingAPI = false;
}

// environmentChanged sends the edited environment to Go and keeps it for
// showing it again.
void environmentChanged() {
    const int row = views.environmentList->currentRow();
    if (views.loadingAPI || row < 0 || row >= views.apiEnvironments.size()) {
        return;
    }
    QJsonObject environment = views.apiEnvironments.at(row).toObject();
    QJsonObject state;
    state[QStringLiteral("protected")] = views.environmentProtected->isChecked();
    state[QStringLiteral("base_url")] = views.environmentBaseURL->text().trimmed();
    state[QStringLiteral("values")] = environmentValueRows();
    state[QStringLiteral("headers")] = rowsToJson(views.environmentHeaders);
    QJsonObject tls;
    tls[QStringLiteral("verify")] = views.tlsVerify->isChecked();
    QJsonArray caFiles;
    for (const QString &line : views.tlsCAFiles->toPlainText().split(QLatin1Char('\n'))) {
        if (!line.trimmed().isEmpty()) {
            caFiles.append(line.trimmed());
        }
    }
    tls[QStringLiteral("ca_files")] = caFiles;
    tls[QStringLiteral("cert_file")] = views.tlsCertFile->text().trimmed();
    tls[QStringLiteral("key_file")] = views.tlsKeyFile->text().trimmed();
    tls[QStringLiteral("key_password_secret")] = views.tlsKeySecret->currentData().toString();
    state[QStringLiteral("tls")] = tls;
    tls[QStringLiteral("own")] = true;
    environment[QStringLiteral("tls")] = tls;
    environment[QStringLiteral("headers")] = state[QStringLiteral("headers")];
    environment[QStringLiteral("protected")] = state[QStringLiteral("protected")];
    environment[QStringLiteral("base_url")] = state[QStringLiteral("base_url")];
    environment[QStringLiteral("values")] = state[QStringLiteral("values")];
    views.apiEnvironments[row] = environment;
    sendCommand({{"command", "edit_environment"}, {"id", environment[QStringLiteral("id")].toString()}, {"state", state}});
}

void apiChanged() {
    if (views.loadingAPI || views.apiID.isEmpty()) {
        return;
    }
    QJsonObject state;
    state[QStringLiteral("headers")] = rowsToJson(views.apiHeaders);
    state[QStringLiteral("auth")] = views.apiAuth->state();
    QJsonObject settings;
    settings[QStringLiteral("timeout_ms")] = views.apiTimeout->value();
    settings[QStringLiteral("follow_redirects")] = views.apiFollowRedirects->isChecked();
    settings[QStringLiteral("max_redirects")] = views.apiMaxRedirects->value();
    settings[QStringLiteral("cookies")] = views.apiCookies->isChecked();
    settings[QStringLiteral("proxy")] = views.apiProxy->text().trimmed();
    state[QStringLiteral("settings")] = settings;
    sendCommand({{"command", "edit_api"}, {"id", views.apiID}, {"state", state}});
}

QWidget *createListEditor(QListWidget *list, QPushButton *add, QPushButton *rename, QPushButton *remove) {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    layout->setContentsMargins(0, 0, 0, 0);
    layout->addWidget(list);
    auto *buttons = new QHBoxLayout();
    buttons->addWidget(add);
    buttons->addWidget(rename);
    buttons->addWidget(remove);
    buttons->addStretch();
    layout->addLayout(buttons);
    return container;
}

} // namespace

QWidget *createAPIEditor() {
    auto *editor = new QWidget();
    auto *layout = new QVBoxLayout(editor);
    layout->setContentsMargins(0, 0, 0, 0);
    auto *tabs = new QTabWidget();

    auto *environments = new QWidget();
    auto *environmentsLayout = new QVBoxLayout(environments);
    views.environmentList = new QListWidget();
    auto *addEnvironment = new QPushButton(QCoreApplication::translate("APIEditor", "Add…"));
    views.renameEnvironment = new QPushButton(QCoreApplication::translate("APIEditor", "Rename…"));
    views.deleteEnvironment = new QPushButton(QCoreApplication::translate("APIEditor", "Delete…"));
    environmentsLayout->addWidget(createListEditor(views.environmentList, addEnvironment, views.renameEnvironment, views.deleteEnvironment), 1);
    auto *form = new QVBoxLayout();
    views.environmentProtected = new QCheckBox(QCoreApplication::translate("APIEditor", "Protected"));
    views.environmentProtected->setToolTip(QCoreApplication::translate("APIEditor", "Requests with methods other than GET, HEAD and OPTIONS require confirmation."));
    form->addWidget(views.environmentProtected);
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Base URL:")));
    views.environmentBaseURL = new TemplateEdit(true);
    views.environmentBaseURL->setPlaceholderText(QCoreApplication::translate("APIEditor", "https://api.example.org"));
    form->addWidget(views.environmentBaseURL);
    views.environmentBaseURLProblem = new QLabel();
    // A single line that may be narrower than its text keeps the layout of
    // the API editor; a wrapping label would shrink the environment list.
    views.environmentBaseURLProblem->setSizePolicy(QSizePolicy::Ignored, QSizePolicy::Fixed);
    views.environmentBaseURLProblem->hide();
    form->addWidget(views.environmentBaseURLProblem);
    // Leaving the base URL field or confirming it with Enter lets Go complete
    // it (ENV-015).
    views.environmentBaseURL->returnPressed = [] {
        if (!views.apiEnvironmentID.isEmpty()) {
            sendCommand({{"command", "leave_base_url"}, {"id", views.apiEnvironmentID}});
        }
    };
    new FocusOutFilter(
        views.environmentBaseURL, [] { views.baseURLEnvironment = views.apiEnvironmentID; },
        [] {
            if (!views.baseURLEnvironment.isEmpty()) {
                sendCommand({{"command", "leave_base_url"}, {"id", views.baseURLEnvironment}});
            }
        });
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Values of the variables:")));
    views.environmentValues = new QTableWidget(0, 3);
    views.environmentValues->setHorizontalHeaderLabels({
        QCoreApplication::translate("APIEditor", "Set"),
        QCoreApplication::translate("APIEditor", "Variable"),
        QCoreApplication::translate("APIEditor", "Value"),
    });
    views.environmentValues->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    views.environmentValues->horizontalHeader()->setStretchLastSection(true);
    views.environmentValues->verticalHeader()->hide();
    form->addWidget(views.environmentValues);
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Values of the secrets:")));
    views.environmentSecrets = new QTableWidget(0, 2);
    views.environmentSecrets->setHorizontalHeaderLabels({
        QCoreApplication::translate("APIEditor", "Secret"),
        QCoreApplication::translate("APIEditor", "Value"),
    });
    views.environmentSecrets->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    views.environmentSecrets->horizontalHeader()->setStretchLastSection(true);
    views.environmentSecrets->verticalHeader()->hide();
    views.environmentSecrets->setItemDelegateForColumn(1, new SecretDelegate(views.environmentSecrets));
    form->addWidget(views.environmentSecrets);
    auto *secretButtons = new QHBoxLayout();
    views.revealSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Reveal"));
    views.clearSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Clear"));
    secretButtons->addWidget(views.revealSecret);
    secretButtons->addWidget(views.clearSecret);
    secretButtons->addStretch();
    form->addLayout(secretButtons);
    views.secretStatus = new QLabel();
    views.secretStatus->setWordWrap(true);
    views.secretStatus->hide();
    form->addWidget(views.secretStatus);
    form->addWidget(new QLabel(QCoreApplication::translate("APIEditor", "Headers of the environment:")));
    views.environmentHeaders = createRowTable();
    form->addWidget(createRowEditor(views.environmentHeaders));
    auto *tlsBox = new QGroupBox(QCoreApplication::translate("APIEditor", "TLS"));
    auto *tlsForm = new QFormLayout(tlsBox);
    tlsForm->setRowWrapPolicy(QFormLayout::WrapAllRows);
    views.tlsInherited = new QLabel(QCoreApplication::translate("APIEditor", "The TLS settings of the base environment apply until they are changed here."));
    views.tlsInherited->setWordWrap(true);
    tlsForm->addRow(views.tlsInherited);
    views.tlsVerify = new QCheckBox(QCoreApplication::translate("APIEditor", "Verify server certificates"));
    tlsForm->addRow(views.tlsVerify);
    views.tlsCAFiles = new QPlainTextEdit();
    views.tlsCAFiles->setPlaceholderText(QCoreApplication::translate("APIEditor", "Additional CA files, one path per line"));
    views.tlsCAFiles->setFixedHeight(views.tlsCAFiles->fontMetrics().lineSpacing() * 3 + 12);
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "CA files:"), views.tlsCAFiles);
    views.tlsCertFile = new QLineEdit();
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "Client certificate:"), views.tlsCertFile);
    views.tlsKeyFile = new QLineEdit();
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "Client key:"), views.tlsKeyFile);
    views.tlsKeySecret = new QComboBox();
    tlsForm->addRow(QCoreApplication::translate("APIEditor", "Key password secret:"), views.tlsKeySecret);
    form->addWidget(tlsBox);
    environmentsLayout->addLayout(form, 2);
    tabs->addTab(scrollable(environments), QCoreApplication::translate("APIEditor", "Environments"));

    views.variableList = new QListWidget();
    auto *addVariable = new QPushButton(QCoreApplication::translate("APIEditor", "Add…"));
    auto *renameVariable = new QPushButton(QCoreApplication::translate("APIEditor", "Rename…"));
    auto *deleteVariable = new QPushButton(QCoreApplication::translate("APIEditor", "Delete…"));
    tabs->addTab(createListEditor(views.variableList, addVariable, renameVariable, deleteVariable), QCoreApplication::translate("APIEditor", "Variables"));

    views.secretList = new QListWidget();
    auto *addSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Add…"));
    auto *renameSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Rename…"));
    auto *deleteSecret = new QPushButton(QCoreApplication::translate("APIEditor", "Delete…"));
    tabs->addTab(createListEditor(views.secretList, addSecret, renameSecret, deleteSecret), QCoreApplication::translate("APIEditor", "Secrets"));
    QObject::connect(addSecret, &QPushButton::clicked, editor, []() {
        const QString name = askName(QCoreApplication::translate("APIEditor", "New secret"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_secret"}, {"id", views.apiID}, {"name", name}});
        }
    });
    QObject::connect(renameSecret, &QPushButton::clicked, editor, []() {
        const QListWidgetItem *item = views.secretList->currentItem();
        if (item == nullptr) {
            return;
        }
        const QString name = askName(QCoreApplication::translate("APIEditor", "Rename secret"), QCoreApplication::translate("Workspace", "Name:"), item->text());
        if (!name.isEmpty()) {
            sendCommand({{"command", "rename_secret"}, {"id", item->data(Qt::UserRole).toString()}, {"name", name}});
        }
    });
    QObject::connect(deleteSecret, &QPushButton::clicked, editor, []() {
        if (const QString id = currentID(views.secretList); !id.isEmpty()) {
            sendCommand({{"command", "delete_secret"}, {"id", id}});
        }
    });
    QObject::connect(views.revealSecret, &QPushButton::clicked, editor, []() {
        if (!views.revealedSecret.isEmpty()) {
            hideSecret();
            return;
        }
        if (const QString id = currentSecretID(); !id.isEmpty()) {
            sendCommand({{"command", "reveal_secret"}, {"id", id}, {"environment", views.apiEnvironmentID}});
        }
    });
    QObject::connect(views.clearSecret, &QPushButton::clicked, editor, []() {
        if (const QString id = currentSecretID(); !id.isEmpty()) {
            sendCommand({{"command", "clear_secret"}, {"id", id}, {"environment", views.apiEnvironmentID}});
        }
    });
    // Leaving the revealed value hides it again (SEC-011).
    QObject::connect(views.environmentSecrets, &QTableWidget::currentCellChanged, editor, [](int row, int, int previous, int) {
        if (row != previous) {
            hideSecret();
        }
    });

    views.apiHeaders = createRowTable();
    tabs->addTab(createRowEditor(views.apiHeaders), QCoreApplication::translate("APIEditor", "Headers"));
    views.apiAuth = new AuthEditor(false);
    views.apiAuth->changed = apiChanged;
    tabs->addTab(scrollable(views.apiAuth), QCoreApplication::translate("APIEditor", "Auth"));
    auto *settings = new QWidget();
    auto *settingsForm = new QFormLayout(settings);
    settingsForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
    views.apiTimeout = new QSpinBox();
    views.apiTimeout->setRange(0, 3600000);
    views.apiTimeout->setSuffix(QCoreApplication::translate("APIEditor", " ms"));
    settingsForm->addRow(QCoreApplication::translate("APIEditor", "Timeout:"), views.apiTimeout);
    views.apiFollowRedirects = new QCheckBox(QCoreApplication::translate("APIEditor", "Follow redirects"));
    settingsForm->addRow(views.apiFollowRedirects);
    views.apiMaxRedirects = new QSpinBox();
    views.apiMaxRedirects->setRange(0, 100);
    settingsForm->addRow(QCoreApplication::translate("APIEditor", "At most:"), views.apiMaxRedirects);
    views.apiCookies = new QCheckBox(QCoreApplication::translate("APIEditor", "Store and send cookies"));
    auto *clearCookies = new QPushButton(QCoreApplication::translate("APIEditor", "Clear cookies"));
    clearCookies->setToolTip(QCoreApplication::translate("APIEditor", "Discards the cookies of the active environment."));
    views.clearCookies = clearCookies;
    settingsForm->addRow(views.apiCookies);
    settingsForm->addRow(QString(), clearCookies);
    views.apiProxy = new QLineEdit();
    views.apiProxy->setPlaceholderText(QCoreApplication::translate("APIEditor", "From HTTP_PROXY, HTTPS_PROXY and NO_PROXY"));
    settingsForm->addRow(QCoreApplication::translate("APIEditor", "Proxy:"), views.apiProxy);
    tabs->addTab(settings, QCoreApplication::translate("APIEditor", "Settings"));
    layout->addWidget(tabs);
    QObject::connect(views.apiTimeout, QOverload<int>::of(&QSpinBox::valueChanged), editor, apiChanged);
    QObject::connect(views.apiMaxRedirects, QOverload<int>::of(&QSpinBox::valueChanged), editor, apiChanged);
    QObject::connect(views.apiFollowRedirects, &QCheckBox::toggled, editor, apiChanged);
    QObject::connect(views.apiCookies, &QCheckBox::toggled, editor, apiChanged);
    QObject::connect(views.apiProxy, &QLineEdit::textEdited, editor, apiChanged);
    QObject::connect(clearCookies, &QPushButton::clicked, editor, []() { sendCommand({{"command", "clear_cookies"}, {"id", views.apiID}}); });
    QObject::connect(views.tlsVerify, &QCheckBox::toggled, editor, environmentChanged);
    QObject::connect(views.tlsCAFiles, &QPlainTextEdit::textChanged, editor, environmentChanged);
    QObject::connect(views.tlsCertFile, &QLineEdit::textEdited, editor, environmentChanged);
    QObject::connect(views.tlsKeyFile, &QLineEdit::textEdited, editor, environmentChanged);
    QObject::connect(views.tlsKeySecret, QOverload<int>::of(&QComboBox::activated), editor, environmentChanged);

    QObject::connect(views.environmentList, &QListWidget::currentRowChanged, editor, loadEnvironment);
    QObject::connect(views.environmentProtected, &QCheckBox::toggled, editor, environmentChanged);
    QObject::connect(views.environmentBaseURL, &QPlainTextEdit::textChanged, editor, environmentChanged);
    QObject::connect(views.environmentValues, &QTableWidget::itemChanged, editor, [](QTableWidgetItem *item) {
        if (views.loadingAPI) {
            return;
        }
        // Editing a value sets it.
        if (item->column() == 2) {
            views.loadingAPI = true;
            views.environmentValues->item(item->row(), 0)->setCheckState(Qt::Checked);
            views.loadingAPI = false;
        }
        environmentChanged();
    });
    watchTable(views.apiHeaders, apiChanged);
    watchTable(views.environmentHeaders, environmentChanged);
    QObject::connect(addEnvironment, &QPushButton::clicked, editor, []() {
        const QString name = askName(QCoreApplication::translate("APIEditor", "New environment"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_environment"}, {"id", views.apiID}, {"name", name}});
        }
    });
    QObject::connect(views.renameEnvironment, &QPushButton::clicked, editor, []() {
        const int row = views.environmentList->currentRow();
        if (row < 0 || row >= views.apiEnvironments.size()) {
            return;
        }
        const QJsonObject environment = views.apiEnvironments.at(row).toObject();
        const QString name = askName(QCoreApplication::translate("APIEditor", "Rename environment"), QCoreApplication::translate("Workspace", "Name:"),
                                     environment[QStringLiteral("name")].toString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "rename_environment"}, {"id", environment[QStringLiteral("id")].toString()}, {"name", name}});
        }
    });
    QObject::connect(views.deleteEnvironment, &QPushButton::clicked, editor, []() {
        if (const QString id = currentID(views.environmentList); !id.isEmpty()) {
            sendCommand({{"command", "delete_environment"}, {"id", id}});
        }
    });
    QObject::connect(addVariable, &QPushButton::clicked, editor, []() {
        const QString name = askName(QCoreApplication::translate("APIEditor", "New variable"), QCoreApplication::translate("Workspace", "Name:"), QString());
        if (!name.isEmpty()) {
            sendCommand({{"command", "new_variable"}, {"id", views.apiID}, {"name", name}});
        }
    });
    QObject::connect(renameVariable, &QPushButton::clicked, editor, []() {
        const QListWidgetItem *item = views.variableList->currentItem();
        if (item == nullptr) {
            return;
        }
        const QString name = askName(QCoreApplication::translate("APIEditor", "Rename variable"), QCoreApplication::translate("Workspace", "Name:"), item->text());
        if (!name.isEmpty()) {
            sendCommand({{"command", "rename_variable"}, {"id", item->data(Qt::UserRole).toString()}, {"name", name}});
        }
    });
    QObject::connect(deleteVariable, &QPushButton::clicked, editor, []() {
        if (const QString id = currentID(views.variableList); !id.isEmpty()) {
            sendCommand({{"command", "delete_variable"}, {"id", id}});
        }
    });
    return editor;
}

} // namespace bridge_internal

using namespace bridge_internal;

void bridge_leave_base_url(int reason) {
    QFocusEvent entered(QEvent::FocusIn, Qt::OtherFocusReason);
    QCoreApplication::sendEvent(views.environmentBaseURL, &entered);
    const Qt::FocusReason reasons[] = {Qt::TabFocusReason, Qt::PopupFocusReason, Qt::ActiveWindowFocusReason};
    QFocusEvent left(QEvent::FocusOut, reasons[reason]);
    QCoreApplication::sendEvent(views.environmentBaseURL, &left);
}

void bridge_confirm_base_url(void) {
    QKeyEvent press(QEvent::KeyPress, Qt::Key_Return, Qt::NoModifier, QStringLiteral("\r"));
    QCoreApplication::sendEvent(views.environmentBaseURL, &press);
}

int bridge_base_url_field(char *text, size_t size, char *problem, size_t problem_size) {
    const auto copy = [](const QString &value, char *target, size_t capacity) {
        const QByteArray data = value.toUtf8();
        const size_t length = qMin(capacity - 1, static_cast<size_t>(data.size()));
        std::memcpy(target, data.constData(), length);
        target[length] = '\0';
    };
    copy(views.environmentBaseURL->text(), text, size);
    copy(views.environmentBaseURLProblem->isHidden() ? QString() : views.environmentBaseURLProblem->text(), problem, problem_size);
    return fieldMarked(views.environmentBaseURL);
}

void bridge_emit_editor_states(void) {
    apiChanged();
    environmentChanged();
}

void bridge_click_clear_cookies(void) {
    views.clearCookies->click();
}

int bridge_insecure_shown(void) {
    return !views.insecureIndicator->isHidden();
}

int bridge_environment_list_height(void) {
    QCoreApplication::processEvents();
    views.environmentList->window()->layout()->activate();
    QCoreApplication::processEvents();
    return views.environmentList->height();
}

void bridge_show_api(const char *data, size_t length) {
    const QJsonObject api = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    const QString id = api[QStringLiteral("id")].toString();
    const QString shownEnvironment = id == views.apiID ? views.apiEnvironmentID : QString();
    views.loadingAPI = true;
    views.requestLoaded = false;
    views.apiID = id;
    views.apiEnvironments = api[QStringLiteral("environments")].toArray();
    views.environmentList->clear();
    int current = 0;
    for (qsizetype idx = 0; idx < views.apiEnvironments.size(); ++idx) {
        const QJsonObject environment = views.apiEnvironments.at(idx).toObject();
        views.environmentList->addItem(listItem(environmentText(environment), environment[QStringLiteral("id")].toString()));
        if (environment[QStringLiteral("id")].toString() == shownEnvironment) {
            current = static_cast<int>(idx);
        }
    }
    views.variableList->clear();
    for (const QJsonValue &value : api[QStringLiteral("variables")].toArray()) {
        const QJsonObject variable = value.toObject();
        views.variableList->addItem(listItem(variable[QStringLiteral("name")].toString(), variable[QStringLiteral("id")].toString()));
    }
    views.apiSecrets = api[QStringLiteral("secrets")].toArray();
    views.secretsAvailable = api[QStringLiteral("secrets_available")].toBool();
    views.secretStates = QJsonObject();
    views.secretList->clear();
    for (const QJsonValue &value : views.apiSecrets) {
        const QJsonObject declaration = value.toObject();
        views.secretList->addItem(listItem(declaration[QStringLiteral("name")].toString(), declaration[QStringLiteral("id")].toString()));
    }
    setEditorRows(views.apiHeaders, api[QStringLiteral("headers")].toArray());
    views.apiAuth->setState(api[QStringLiteral("auth")].toObject());
    const QJsonObject settings = api[QStringLiteral("settings")].toObject();
    views.apiTimeout->setValue(settings[QStringLiteral("timeout_ms")].toInt());
    views.apiFollowRedirects->setChecked(settings[QStringLiteral("follow_redirects")].toBool());
    views.apiMaxRedirects->setValue(settings[QStringLiteral("max_redirects")].toInt());
    views.apiCookies->setChecked(settings[QStringLiteral("cookies")].toBool());
    views.apiProxy->setText(settings[QStringLiteral("proxy")].toString());
    views.loadingAPI = false;
    views.environmentList->setCurrentRow(current);
    loadEnvironment(current);
    views.editors->setCurrentIndex(apiPage);
    const QByteArray name = api[QStringLiteral("name")].toString().toUtf8();
    bridge_set_editor_title(name.constData(), static_cast<size_t>(name.size()), api[QStringLiteral("modified")].toBool());
    updateActions();
}

void bridge_set_environments(const char *data, size_t length) {
    const QJsonObject selector = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    {
        const QSignalBlocker blocker(views.environmentSelector);
        views.environmentSelector->clear();
        views.environmentAPI = selector[QStringLiteral("api")].toString();
        for (const QJsonValue &value : selector[QStringLiteral("environments")].toArray()) {
            const QJsonObject environment = value.toObject();
            views.environmentSelector->addItem(environment[QStringLiteral("label")].toString(), environment[QStringLiteral("id")].toString());
        }
        views.environmentSelector->setCurrentIndex(views.environmentSelector->findData(selector[QStringLiteral("active")].toString()));
        views.environmentSelector->setEnabled(!views.environmentAPI.isEmpty());
        views.insecureIndicator->setVisible(selector[QStringLiteral("insecure")].toBool());
    }
    // Whether references have a value depends on the active environment.
    TemplateEdit::rehighlightAll();
    for (QAbstractItemView *view : mainWindow->findChildren<QAbstractItemView *>()) {
        view->viewport()->update();
    }
    updateActions();
}

void bridge_set_secret_states(const char *data, size_t length) {
    const QJsonObject states = QJsonDocument::fromJson(QByteArray(data, static_cast<qsizetype>(length))).object();
    if (states[QStringLiteral("api")].toString() != views.apiID) {
        return;
    }
    views.secretStates = states[QStringLiteral("states")].toObject();
    const QString error = states[QStringLiteral("error")].toString();
    views.secretStatus->setText(error);
    views.secretStatus->setVisible(!error.isEmpty());
    views.revealedSecret.clear();
    showEnvironmentSecrets();
}

void bridge_show_secret_value(const char *environment, size_t environment_length, const char *secret, size_t secret_length,
                              const char *value, size_t value_length) {
    if (QString::fromUtf8(environment, static_cast<qsizetype>(environment_length)) != views.apiEnvironmentID) {
        return;
    }
    views.revealedSecret = QString::fromUtf8(secret, static_cast<qsizetype>(secret_length));
    showEnvironmentSecrets(QString::fromUtf8(value, static_cast<qsizetype>(value_length)));
}

void bridge_set_environment_modified(const char *id, size_t length, int modified) {
    const QString environmentID = QString::fromUtf8(id, static_cast<qsizetype>(length));
    for (qsizetype idx = 0; idx < views.apiEnvironments.size(); ++idx) {
        QJsonObject environment = views.apiEnvironments.at(idx).toObject();
        if (environment[QStringLiteral("id")].toString() == environmentID) {
            environment[QStringLiteral("modified")] = modified != 0;
            views.apiEnvironments[idx] = environment;
            if (QListWidgetItem *item = views.environmentList->item(static_cast<int>(idx))) {
                item->setText(environmentText(environment));
            }
        }
    }
}

void bridge_set_environment_base_url(const char *id, size_t id_length, const char *base_url, size_t base_url_length,
                                     const char *problem, size_t problem_length) {
    const QString environmentID = QString::fromUtf8(id, static_cast<qsizetype>(id_length));
    const QString baseURL = QString::fromUtf8(base_url, static_cast<qsizetype>(base_url_length));
    const QString text = QString::fromUtf8(problem, static_cast<qsizetype>(problem_length));
    for (qsizetype idx = 0; idx < views.apiEnvironments.size(); ++idx) {
        QJsonObject environment = views.apiEnvironments.at(idx).toObject();
        if (environment[QStringLiteral("id")].toString() == environmentID) {
            environment[QStringLiteral("base_url")] = baseURL;
            environment[QStringLiteral("base_url_problem")] = text;
            views.apiEnvironments[idx] = environment;
        }
    }
    if (environmentID != views.apiEnvironmentID) {
        return;
    }
    if (views.environmentBaseURL->text() != baseURL) {
        views.loadingAPI = true;
        views.environmentBaseURL->setText(baseURL);
        views.loadingAPI = false;
    }
    showBaseURLProblem(text);
}
