#ifndef ALVISS_AUTH_EDITOR_H
#define ALVISS_AUTH_EDITOR_H

#include "bridge_internal.h"
#include "template_edit.h"

#include <QAbstractItemModel>
#include <QCheckBox>
#include <QComboBox>
#include <QCoreApplication>
#include <QFormLayout>
#include <QHBoxLayout>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QSpinBox>
#include <QStackedWidget>
#include <QTableWidget>
#include <QVBoxLayout>

#include <functional>

namespace bridge_internal {

// AuthEditor edits an authentication configuration (SPECS Appendix A.8) and
// shows which configuration applies and where it comes from (AUTH-014).
class AuthEditor : public QWidget {
public:
    // inheritable tells whether the element can inherit its
    // authentication, which an API cannot.
    explicit AuthEditor(bool inheritable) {
        auto *layout = new QVBoxLayout(this);
        auto *typeLine = new QHBoxLayout();
        typeLine->addWidget(new QLabel(QCoreApplication::translate("AuthEditor", "Type:")));
        type = new QComboBox();
        if (inheritable) {
            type->addItem(QCoreApplication::translate("AuthEditor", "Inherit"), QStringLiteral("inherit"));
        }
        type->addItem(QCoreApplication::translate("AuthEditor", "None"), QStringLiteral("none"));
        type->addItem(QCoreApplication::translate("AuthEditor", "Basic"), QStringLiteral("basic"));
        type->addItem(QCoreApplication::translate("AuthEditor", "Bearer token"), QStringLiteral("bearer"));
        type->addItem(QCoreApplication::translate("AuthEditor", "API key"), QStringLiteral("api_key"));
        type->addItem(QCoreApplication::translate("AuthEditor", "OAuth 2.0 Client Credentials"), QStringLiteral("oauth2_client_credentials"));
        type->addItem(QCoreApplication::translate("AuthEditor", "Chain"), QStringLiteral("chain"));
        typeLine->addWidget(type, 1);
        layout->addLayout(typeLine);
        applied = new QLabel();
        applied->setWordWrap(true);
        QFont font = applied->font();
        font.setItalic(true);
        applied->setFont(font);
        layout->addWidget(applied);

        pages = new QStackedWidget();
        pages->addWidget(new QWidget());
        auto *basic = new QWidget();
        auto *basicForm = new QFormLayout(basic);
        basicForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        username = addField(basicForm, QCoreApplication::translate("AuthEditor", "Username:"));
        password = addField(basicForm, QCoreApplication::translate("AuthEditor", "Password:"));
        pages->addWidget(basic);
        auto *bearer = new QWidget();
        auto *bearerForm = new QFormLayout(bearer);
        bearerForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        token = addField(bearerForm, QCoreApplication::translate("AuthEditor", "Token:"));
        pages->addWidget(bearer);
        auto *apiKey = new QWidget();
        auto *apiKeyForm = new QFormLayout(apiKey);
        apiKeyForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        keyName = addField(apiKeyForm, QCoreApplication::translate("AuthEditor", "Name:"));
        keyValue = addField(apiKeyForm, QCoreApplication::translate("AuthEditor", "Value:"));
        keyIn = new QComboBox();
        keyIn->addItem(QCoreApplication::translate("AuthEditor", "Header"), QStringLiteral("header"));
        keyIn->addItem(QCoreApplication::translate("AuthEditor", "Query parameter"), QStringLiteral("query"));
        apiKeyForm->addRow(QCoreApplication::translate("AuthEditor", "Send as:"), keyIn);
        pages->addWidget(apiKey);
        auto *oauth = new QWidget();
        auto *oauthLayout = new QVBoxLayout(oauth);
        oauthLayout->setContentsMargins(0, 0, 0, 0);
        auto *oauthForm = new QFormLayout();
        oauthForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        tokenURL = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Token URL:"));
        clientID = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Client ID:"));
        clientSecret = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Client secret:"));
        scope = addField(oauthForm, QCoreApplication::translate("AuthEditor", "Scope:"));
        clientAuth = new QComboBox();
        clientAuth->addItem(QCoreApplication::translate("AuthEditor", "HTTP Basic"), QStringLiteral("basic"));
        clientAuth->addItem(QCoreApplication::translate("AuthEditor", "Request body"), QStringLiteral("post"));
        clientAuth->setToolTip(QCoreApplication::translate("AuthEditor", "client_secret_basic or client_secret_post"));
        oauthForm->addRow(QCoreApplication::translate("AuthEditor", "Client authentication:"), clientAuth);
        margin = new QSpinBox();
        margin->setRange(0, 24 * 60 * 60);
        margin->setSuffix(QCoreApplication::translate("AuthEditor", " s"));
        oauthForm->addRow(QCoreApplication::translate("AuthEditor", "Renew before expiry:"), margin);
        retry = new QCheckBox(QCoreApplication::translate("AuthEditor", "Retry once after 401"));
        retry->setToolTip(QCoreApplication::translate("AuthEditor", "After status 401, obtain a new token and repeat the request once."));
        oauthForm->addRow(retry);
        oauthLayout->addLayout(oauthForm);
        oauthLayout->addWidget(new QLabel(QCoreApplication::translate("AuthEditor", "Additional parameters:")));
        extraParams = createRowTable();
        oauthLayout->addWidget(createRowEditor(extraParams));
        auto *discard = new QPushButton(QCoreApplication::translate("AuthEditor", "Discard cached token"));
        auto *discardLine = new QHBoxLayout();
        discardLine->addWidget(discard);
        discardLine->addStretch();
        oauthLayout->addLayout(discardLine);
        pages->addWidget(oauth);
        // The value of a chain authentication comes from the response of the
        // last request of a chain of the API (AUTH-015).
        auto *chainPage = new QWidget();
        auto *chainForm = new QFormLayout(chainPage);
        chainForm->setRowWrapPolicy(QFormLayout::WrapLongRows);
        chain = new QComboBox();
        chainForm->addRow(QCoreApplication::translate("AuthEditor", "Chain:"), chain);
        chainSource = new QLineEdit();
        chainSource->setPlaceholderText(QStringLiteral("$.access_token"));
        chainSource->setToolTip(QCoreApplication::translate("AuthEditor", "JSONPath of the value in the response of the last request of the chain"));
        chainForm->addRow(QCoreApplication::translate("AuthEditor", "Value:"), chainSource);
        chainApply = new QComboBox();
        chainApply->addItem(QCoreApplication::translate("AuthEditor", "Bearer token"), QStringLiteral("bearer"));
        chainApply->addItem(QCoreApplication::translate("AuthEditor", "Header"), QStringLiteral("header"));
        chainApply->addItem(QCoreApplication::translate("AuthEditor", "Query parameter"), QStringLiteral("query"));
        chainForm->addRow(QCoreApplication::translate("AuthEditor", "Send as:"), chainApply);
        chainName = addField(chainForm, QCoreApplication::translate("AuthEditor", "Name:"));
        pages->addWidget(chainPage);
        layout->addWidget(pages, 1);

        QObject::connect(type, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) {
            pages->setCurrentIndex(page());
            notify();
        });
        for (TemplateEdit *edit : {username, password, token, keyName, keyValue, tokenURL, clientID, clientSecret, scope, chainName}) {
            QObject::connect(edit, &QPlainTextEdit::textChanged, this, [this]() { notify(); });
        }
        QObject::connect(keyIn, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) { notify(); });
        QObject::connect(chain, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) { notify(); });
        QObject::connect(chainApply, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) {
            chainName->setEnabled(chainApply->currentData().toString() != QLatin1String("bearer"));
            notify();
        });
        QObject::connect(chainSource, &QLineEdit::textChanged, this, [this]() { notify(); });
        QObject::connect(clientAuth, QOverload<int>::of(&QComboBox::currentIndexChanged), this, [this](int) { notify(); });
        QObject::connect(margin, QOverload<int>::of(&QSpinBox::valueChanged), this, [this](int) { notify(); });
        QObject::connect(retry, &QCheckBox::toggled, this, [this]() { notify(); });
        QObject::connect(extraParams->model(), &QAbstractItemModel::dataChanged, this, [this]() { notify(); });
        QObject::connect(extraParams->model(), &QAbstractItemModel::rowsRemoved, this, [this]() { notify(); });
        QObject::connect(extraParams->model(), &QAbstractItemModel::rowsInserted, this, [this]() { notify(); });
        QObject::connect(discard, &QPushButton::clicked, this, []() { sendCommand({{"command", "discard_token"}, {"id", selectedID()}}); });
    }

    void setState(const QJsonObject &auth) {
        loading = true;
        const int index = type->findData(auth[QStringLiteral("type")].toString());
        type->setCurrentIndex(index >= 0 ? index : 0);
        pages->setCurrentIndex(page());
        applied->setText(auth[QStringLiteral("applied")].toString());
        username->setText(auth[QStringLiteral("username")].toString());
        password->setText(auth[QStringLiteral("password")].toString());
        token->setText(auth[QStringLiteral("token")].toString());
        keyName->setText(auth[QStringLiteral("name")].toString());
        keyValue->setText(auth[QStringLiteral("value")].toString());
        keyIn->setCurrentIndex(qMax(0, keyIn->findData(auth[QStringLiteral("in")].toString())));
        tokenURL->setText(auth[QStringLiteral("token_url")].toString());
        clientID->setText(auth[QStringLiteral("client_id")].toString());
        clientSecret->setText(auth[QStringLiteral("client_secret")].toString());
        scope->setText(auth[QStringLiteral("scope")].toString());
        clientAuth->setCurrentIndex(qMax(0, clientAuth->findData(auth[QStringLiteral("client_auth")].toString())));
        margin->setValue(auth.contains(QStringLiteral("expiry_margin_s")) ? auth[QStringLiteral("expiry_margin_s")].toInt() : 30);
        retry->setChecked(auth[QStringLiteral("retry_on_401")].toBool());
        setEditorRows(extraParams, auth[QStringLiteral("extra_params")].toArray());
        chain->clear();
        for (const QJsonValue &value : auth[QStringLiteral("chains")].toArray()) {
            chain->addItem(value.toObject()[QStringLiteral("name")].toString(), value.toObject()[QStringLiteral("id")].toString());
        }
        chain->setCurrentIndex(qMax(0, chain->findData(auth[QStringLiteral("chain")].toString())));
        chainSource->setText(auth[QStringLiteral("source")].toString());
        chainApply->setCurrentIndex(qMax(0, chainApply->findData(auth[QStringLiteral("apply")].toString())));
        chainName->setText(auth[QStringLiteral("name")].toString());
        chainName->setEnabled(chainApply->currentData().toString() != QLatin1String("bearer"));
        loading = false;
    }

    QJsonObject state() const {
        QJsonObject auth;
        auth[QStringLiteral("type")] = type->currentData().toString();
        auth[QStringLiteral("username")] = username->text();
        auth[QStringLiteral("password")] = password->text();
        auth[QStringLiteral("token")] = token->text();
        auth[QStringLiteral("name")] = keyName->text();
        auth[QStringLiteral("value")] = keyValue->text();
        auth[QStringLiteral("in")] = keyIn->currentData().toString();
        auth[QStringLiteral("token_url")] = tokenURL->text().trimmed();
        auth[QStringLiteral("client_id")] = clientID->text();
        auth[QStringLiteral("client_secret")] = clientSecret->text();
        auth[QStringLiteral("scope")] = scope->text();
        auth[QStringLiteral("client_auth")] = clientAuth->currentData().toString();
        auth[QStringLiteral("expiry_margin_s")] = margin->value();
        auth[QStringLiteral("retry_on_401")] = retry->isChecked();
        auth[QStringLiteral("extra_params")] = rowsToJson(extraParams);
        auth[QStringLiteral("chain")] = chain->currentData().toString();
        auth[QStringLiteral("source")] = chainSource->text().trimmed();
        auth[QStringLiteral("apply")] = chainApply->currentData().toString();
        if (auth[QStringLiteral("type")].toString() == QLatin1String("chain")) {
            auth[QStringLiteral("name")] = chainName->text();
        }
        return auth;
    }

    // changed is called whenever the user changes the configuration.
    std::function<void()> changed;

private:
    static TemplateEdit *addField(QFormLayout *form, const QString &label) {
        auto *edit = new TemplateEdit(true);
        form->addRow(label, edit);
        return edit;
    }

    int page() const {
        const QString current = type->currentData().toString();
        if (current == QLatin1String("basic")) {
            return 1;
        }
        if (current == QLatin1String("bearer")) {
            return 2;
        }
        if (current == QLatin1String("api_key")) {
            return 3;
        }
        if (current == QLatin1String("oauth2_client_credentials")) {
            return 4;
        }
        if (current == QLatin1String("chain")) {
            return 5;
        }
        return 0;
    }

    void notify() {
        if (!loading && changed) {
            changed();
        }
    }

    bool loading = false;
    QComboBox *type = nullptr;
    QLabel *applied = nullptr;
    QStackedWidget *pages = nullptr;
    TemplateEdit *username = nullptr;
    TemplateEdit *password = nullptr;
    TemplateEdit *token = nullptr;
    TemplateEdit *keyName = nullptr;
    TemplateEdit *keyValue = nullptr;
    QComboBox *keyIn = nullptr;
    TemplateEdit *tokenURL = nullptr;
    TemplateEdit *clientID = nullptr;
    TemplateEdit *clientSecret = nullptr;
    TemplateEdit *scope = nullptr;
    QComboBox *clientAuth = nullptr;
    QSpinBox *margin = nullptr;
    QCheckBox *retry = nullptr;
    QTableWidget *extraParams = nullptr;
    QComboBox *chain = nullptr;
    QLineEdit *chainSource = nullptr;
    QComboBox *chainApply = nullptr;
    TemplateEdit *chainName = nullptr;
};

} // namespace bridge_internal

#endif
