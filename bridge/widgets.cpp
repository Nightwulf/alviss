#include "bridge_internal.h"
#include "template_edit.h"

#include <QAction>
#include <QComboBox>
#include <QCoreApplication>
#include <QFileDialog>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QJsonArray>
#include <QJsonObject>
#include <QLabel>
#include <QListWidget>
#include <QMainWindow>
#include <QMenu>
#include <QPalette>
#include <QPushButton>
#include <QScrollArea>
#include <QTableWidget>
#include <QVBoxLayout>

#include <cstring>

namespace bridge_internal {

QColor errorColor() {
    return darkPalette() ? QColor(0xff, 0x6b, 0x6b) : QColor(0xc0, 0x1c, 0x28);
}

// markField shows the text of widget in the error color while marked
// (ENV-016, HTTP-025). Only the text color is set, so all other colors keep
// following the appearance.
void markField(QWidget *widget, bool marked) {
    QPalette palette;
    if (marked) {
        palette.setColor(QPalette::Text, errorColor());
    }
    widget->setPalette(palette);
}

// fieldMarked reports whether markField marked widget.
bool fieldMarked(const QWidget *widget) {
    return widget->palette().color(QPalette::Text) == errorColor();
}

QTableWidget *createRowTable() {
    auto *table = new QTableWidget(0, 3);
    table->setHorizontalHeaderLabels({
        QCoreApplication::translate("RequestEditor", "On"),
        QCoreApplication::translate("RequestEditor", "Name"),
        QCoreApplication::translate("RequestEditor", "Value"),
    });
    table->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    table->horizontalHeader()->setStretchLastSection(true);
    table->verticalHeader()->hide();
    table->setItemDelegateForColumn(2, new TemplateDelegate(table));
    return table;
}

QTableWidgetItem *checkItem(bool checked) {
    auto *item = new QTableWidgetItem();
    item->setFlags(Qt::ItemIsUserCheckable | Qt::ItemIsEnabled | Qt::ItemIsSelectable);
    item->setCheckState(checked ? Qt::Checked : Qt::Unchecked);
    return item;
}

QTableWidgetItem *readOnlyItem(const QString &text) {
    auto *item = new QTableWidgetItem(text);
    item->setFlags(Qt::ItemIsEnabled | Qt::ItemIsSelectable);
    return item;
}

namespace {

void addRow(QTableWidget *table, const QString &name, const QString &value, bool enabled) {
    const int row = table->rowCount();
    table->insertRow(row);
    table->setItem(row, 0, checkItem(enabled));
    table->setItem(row, 1, new QTableWidgetItem(name));
    table->setItem(row, 2, new QTableWidgetItem(value));
}

} // namespace

QWidget *createBand(QBoxLayout *content) {
    // The band fits a combo box as well as two lines of text, such as an
    // error message of a send operation (RSP-029).
    const QComboBox probe;
    const int height = qMax(probe.sizeHint().height(), 2 * probe.fontMetrics().lineSpacing());
    auto *band = new QWidget();
    content->setContentsMargins(0, 0, 0, 0);
    band->setLayout(content);
    band->setFixedHeight(height);
    return band;
}

QWidget *scrollable(QWidget *page) {
    auto *area = new QScrollArea();
    area->setFrameShape(QFrame::NoFrame);
    area->setWidgetResizable(true);
    area->setWidget(page);
    // The page keeps the background of the tab instead of the one the
    // scroll area gives it.
    area->viewport()->setAutoFillBackground(false);
    page->setAutoFillBackground(false);
    return area;
}

QWidget *createRowEditor(QTableWidget *table) {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    layout->addWidget(table);
    auto *buttons = new QHBoxLayout();
    auto *add = new QPushButton(QCoreApplication::translate("RequestEditor", "Add"));
    auto *remove = new QPushButton(QCoreApplication::translate("RequestEditor", "Remove"));
    buttons->addWidget(add);
    buttons->addWidget(remove);
    buttons->addStretch();
    layout->addLayout(buttons);
    QObject::connect(add, &QPushButton::clicked, table, [table]() {
        addRow(table, QString(), QString(), true);
        table->setCurrentCell(table->rowCount() - 1, 1);
        table->editItem(table->item(table->rowCount() - 1, 1));
    });
    QObject::connect(remove, &QPushButton::clicked, table, [table]() {
        if (const int row = table->currentRow(); row >= 0) {
            table->removeRow(row);
        }
    });
    return container;
}

QJsonArray rowsToJson(QTableWidget *table) {
    QJsonArray rows;
    for (int row = 0; row < table->rowCount(); ++row) {
        if (table->item(row, 0) == nullptr || table->item(row, 1) == nullptr || table->item(row, 2) == nullptr) {
            continue;
        }
        QJsonObject entry;
        entry[QStringLiteral("enabled")] = table->item(row, 0)->checkState() == Qt::Checked;
        entry[QStringLiteral("name")] = table->item(row, 1)->text();
        entry[QStringLiteral("value")] = table->item(row, 2)->text();
        rows.append(entry);
    }
    return rows;
}

void setEditorRows(QTableWidget *table, const QJsonArray &rows) {
    table->setRowCount(0);
    for (const QJsonValue &value : rows) {
        const QJsonObject row = value.toObject();
        addRow(table, row[QStringLiteral("name")].toString(), row[QStringLiteral("value")].toString(),
               row[QStringLiteral("enabled")].toBool());
    }
}

// createInheritedTable creates the table of inherited headers. Unchecking a
// header suppresses it (HTTP-023).
QTableWidget *createInheritedTable() {
    auto *table = new QTableWidget(0, 4);
    table->setHorizontalHeaderLabels({
        QCoreApplication::translate("RequestEditor", "Send"),
        QCoreApplication::translate("RequestEditor", "Name"),
        QCoreApplication::translate("RequestEditor", "Value"),
        QCoreApplication::translate("RequestEditor", "From"),
    });
    table->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    table->horizontalHeader()->setSectionResizeMode(2, QHeaderView::Stretch);
    table->verticalHeader()->hide();
    table->setItemDelegateForColumn(2, new TemplateDelegate(table));
    return table;
}

void setInheritedRows(QTableWidget *table, const QJsonArray &rows) {
    table->setRowCount(0);
    for (const QJsonValue &value : rows) {
        const QJsonObject entry = value.toObject();
        const int row = table->rowCount();
        const QString from = entry[QStringLiteral("from")].toString();
        table->insertRow(row);
        table->setItem(row, 0, checkItem(entry[QStringLiteral("sent")].toBool()));
        table->setItem(row, 1, readOnlyItem(entry[QStringLiteral("name")].toString()));
        table->setItem(row, 2, readOnlyItem(entry[QStringLiteral("value")].toString()));
        table->setItem(row, 3, readOnlyItem(from.isEmpty() ? QCoreApplication::translate("RequestEditor", "not inherited") : from));
    }
}

QJsonArray suppressedNames(QTableWidget *table) {
    QJsonArray names;
    for (int row = 0; row < table->rowCount(); ++row) {
        if (table->item(row, 0) != nullptr && table->item(row, 1) != nullptr && table->item(row, 0)->checkState() != Qt::Checked) {
            names.append(table->item(row, 1)->text());
        }
    }
    return names;
}

QWidget *createHeaderEditor(QTableWidget *own, QTableWidget *inherited) {
    auto *container = new QWidget();
    auto *layout = new QVBoxLayout(container);
    layout->setContentsMargins(0, 0, 0, 0);
    layout->addWidget(createRowEditor(own), 3);
    auto *label = new QLabel(QCoreApplication::translate("RequestEditor", "Inherited headers (uncheck to suppress):"));
    label->setWordWrap(true);
    layout->addWidget(label);
    layout->addWidget(inherited, 2);
    return container;
}

// chooseFile lets the user choose a file for the body or a part. Go stores
// its path relative to the workspace file (HTTP-005).
void chooseFile(const char *target, int position) {
    const QString path = QFileDialog::getOpenFileName(mainWindow, QCoreApplication::translate("RequestEditor", "Choose file"), QString(), QString(),
                                                      nullptr, QFileDialog::DontUseNativeDialog);
    if (!path.isEmpty()) {
        sendCommand({{"command", "choose_file"}, {"target", target}, {"position", position}, {"path", path}});
    }
}

QListWidgetItem *listItem(const QString &text, const QString &id) {
    auto *item = new QListWidgetItem(text);
    item->setData(Qt::UserRole, id);
    return item;
}

QString currentID(QListWidget *list) {
    const QListWidgetItem *item = list->currentItem();
    return item != nullptr ? item->data(Qt::UserRole).toString() : QString();
}

QTableWidget *createReadOnlyTable(const QStringList &labels) {
    auto *table = new QTableWidget(0, static_cast<int>(labels.size()));
    table->setHorizontalHeaderLabels(labels);
    table->setEditTriggers(QAbstractItemView::NoEditTriggers);
    table->horizontalHeader()->setSectionResizeMode(0, QHeaderView::ResizeToContents);
    table->horizontalHeader()->setStretchLastSection(true);
    table->verticalHeader()->hide();
    return table;
}

void setRows(QTableWidget *table, const QList<QStringList> &rows) {
    table->setRowCount(static_cast<int>(rows.size()));
    for (int row = 0; row < rows.size(); ++row) {
        for (int column = 0; column < rows[row].size(); ++column) {
            table->setItem(row, column, new QTableWidgetItem(rows[row][column]));
        }
    }
}

// copyText copies value into target, at most capacity bytes including the
// terminating NUL.
void copyText(const QString &value, char *target, size_t capacity) {
    const QByteArray data = value.toUtf8();
    const size_t length = qMin(capacity - 1, static_cast<size_t>(data.size()));
    std::memcpy(target, data.constData(), length);
    target[length] = '\0';
}

// menuEntry builds menu, returns whether its last entry is enabled and
// triggers that entry if trigger is set.
int menuEntry(QMenu *menu, int trigger) {
    QAction *entry = menu->actions().last();
    const bool enabled = entry->isEnabled();
    if (trigger && enabled) {
        entry->trigger();
    }
    delete menu;
    return enabled;
}

} // namespace bridge_internal
