#ifndef ALVISS_ELIDED_LABEL_H
#define ALVISS_ELIDED_LABEL_H

#include "bridge_internal.h"

#include <QCoreApplication>
#include <QDialog>
#include <QDialogButtonBox>
#include <QMouseEvent>
#include <QPaintEvent>
#include <QPainter>
#include <QPalette>
#include <QPlainTextEdit>
#include <QTextLayout>
#include <QVBoxLayout>

namespace bridge_internal {

// FocusOutFilter calls entered when its widget gains the focus and left when
// the user leaves it. Opening a completion popup or switching to another
// window does not leave it.
// ElidedLabel shows a text in at most maxLines lines of its width, shortened
// with "…" at the end if it is longer. Its width never depends on the text,
// so the columns of the main window keep their widths (PLAT-016). While
// clickable, a click shows the complete text in a popup from which it can be
// selected and copied (RSP-029, RSP-030).
class ElidedLabel : public QWidget {
public:
    explicit ElidedLabel(int maxLines, QWidget *parent = nullptr) : QWidget(parent), maxLines(maxLines) {
        setSizePolicy(QSizePolicy::Ignored, QSizePolicy::Fixed);
    }

    QString text() const {
        return fullText;
    }

    // setText shows text; clickable makes a click open the popup.
    void setText(const QString &text, bool clickable = false) {
        fullText = text;
        this->clickable = clickable && !text.isEmpty();
        setCursor(this->clickable ? Qt::PointingHandCursor : Qt::ArrowCursor);
        setToolTip(this->clickable ? QCoreApplication::translate("ResponseView", "Click to see the complete message") : QString());
        updateGeometry();
        update();
    }

    void clear() {
        setText(QString());
    }

    QSize sizeHint() const override {
        return QSize(0, lineCount() * fontMetrics().lineSpacing());
    }

    QSize minimumSizeHint() const override {
        return sizeHint();
    }

    // shownLines returns the lines as painted in the current width.
    QStringList shownLines() const {
        return layoutLines(contentsRect().width());
    }

    // messagePopup returns the popup opened by a click, if any.
    QDialog *messagePopup() const {
        return popup;
    }

    // clickText opens the popup with the complete text, as a click does. It
    // returns the popup, or nullptr if the label is not clickable.
    QDialog *clickText() {
        if (!clickable) {
            return nullptr;
        }
        if (popup == nullptr) {
            popup = new QDialog(window());
            popup->setWindowTitle(QCoreApplication::translate("ResponseView", "Message"));
            auto *layout = new QVBoxLayout(popup);
            popupText = new QPlainTextEdit();
            popupText->setReadOnly(true);
            layout->addWidget(popupText);
            auto *buttons = new QDialogButtonBox(QDialogButtonBox::Close);
            QObject::connect(buttons, &QDialogButtonBox::rejected, popup, &QDialog::close);
            layout->addWidget(buttons);
            popup->resize(600, 300);
        }
        popupText->setPlainText(fullText);
        popup->show();
        popup->raise();
        return popup;
    }

protected:
    void paintEvent(QPaintEvent *) override {
        QPainter painter(this);
        painter.setPen(palette().color(QPalette::WindowText));
        const QRect area = contentsRect();
        int top = area.top();
        for (const QString &line : shownLines()) {
            painter.drawText(QRect(area.left(), top, area.width(), fontMetrics().lineSpacing()), Qt::AlignLeft | Qt::AlignVCenter, line);
            top += fontMetrics().lineSpacing();
        }
    }

    void mouseReleaseEvent(QMouseEvent *event) override {
        if (event->button() == Qt::LeftButton) {
            clickText();
        }
        QWidget::mouseReleaseEvent(event);
    }

    void resizeEvent(QResizeEvent *event) override {
        QWidget::resizeEvent(event);
        updateGeometry();
    }

private:
    // lineCount returns the number of lines the text takes, at most maxLines
    // and at least one.
    int lineCount() const {
        return qBound(1, static_cast<int>(layoutLines(contentsRect().width()).size()), maxLines);
    }

    // layoutLines breaks the text into at most maxLines lines of width and
    // shortens the last one with "…" if text remains.
    QStringList layoutLines(int width) const {
        QStringList lines;
        QString text = fullText;
        text.replace(QLatin1Char('\n'), QLatin1Char(' '));
        if (text.isEmpty() || width <= 0) {
            return lines;
        }
        QTextLayout layout(text, font());
        QTextOption option;
        option.setWrapMode(QTextOption::WrapAtWordBoundaryOrAnywhere);
        layout.setTextOption(option);
        layout.beginLayout();
        for (;;) {
            QTextLine line = layout.createLine();
            if (!line.isValid()) {
                break;
            }
            line.setLineWidth(width);
            if (static_cast<int>(lines.size()) == maxLines - 1) {
                lines.append(fontMetrics().elidedText(text.mid(line.textStart()), Qt::ElideRight, width));
                break;
            }
            lines.append(text.mid(line.textStart(), line.textLength()).trimmed());
        }
        layout.endLayout();
        return lines;
    }

    int maxLines;
    QString fullText;
    bool clickable = false;
    QDialog *popup = nullptr;
    QPlainTextEdit *popupText = nullptr;
};

} // namespace bridge_internal

#endif
