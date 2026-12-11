#include "_cgo_export.h"
#include "bridge_internal.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QRegularExpression>
#include <QTextCharFormat>

#include <cstdlib>

namespace bridge_internal {

namespace {

// Line states of the syntax rules: a line may end inside an XML comment.
constexpr int outsideComment = 0;
constexpr int insideComment = 1;

// addMatches adds the matches of pattern, or of its group, in text with color.
void addMatches(QList<SyntaxFormat> &formats, const QString &text, const QRegularExpression &pattern, const QColor &color, int group = 0) {
    auto matches = pattern.globalMatch(text);
    while (matches.hasNext()) {
        auto match = matches.next();
        formats.append({match.capturedStart(group), match.capturedLength(group), color});
    }
}

void addJsonFormats(QList<SyntaxFormat> &formats, const QString &text) {
    static const QRegularExpression literal(QStringLiteral("\\b(?:true|false|null)\\b"));
    static const QRegularExpression number(QStringLiteral("-?\\b\\d+(?:\\.\\d+)?(?:[eE][+-]?\\d+)?\\b"));
    static const QRegularExpression string(QStringLiteral("\"(?:[^\"\\\\]|\\\\.)*\""));
    static const QRegularExpression key(QStringLiteral("(\"(?:[^\"\\\\]|\\\\.)*\")\\s*:"));
    const HighlightColors colors = highlightColors();
    addMatches(formats, text, literal, colors.literal);
    addMatches(formats, text, number, colors.number);
    addMatches(formats, text, string, colors.string);
    addMatches(formats, text, key, colors.key, 1);
}

// addXmlFormats adds the XML formats of text and returns the state of the
// line, given that of the previous line.
int addXmlFormats(QList<SyntaxFormat> &formats, const QString &text, int previous) {
    static const QRegularExpression attribute(QStringLiteral("([A-Za-z_][\\w:.-]*)\\s*="));
    static const QRegularExpression value(QStringLiteral("\"[^\"]*\"|'[^']*'"));
    static const QRegularExpression tag(QStringLiteral("</?[A-Za-z_][\\w:.-]*|<\\?[\\w:.-]*|\\?>|/?>"));
    const HighlightColors colors = highlightColors();
    addMatches(formats, text, attribute, colors.literal, 1);
    addMatches(formats, text, value, colors.string);
    addMatches(formats, text, tag, colors.key);
    qsizetype start = previous == insideComment ? 0 : text.indexOf(QStringLiteral("<!--"));
    while (start >= 0) {
        const qsizetype end = text.indexOf(QStringLiteral("-->"), start);
        if (end < 0) {
            formats.append({start, text.length() - start, colors.comment});
            return insideComment;
        }
        formats.append({start, end + 3 - start, colors.comment});
        start = text.indexOf(QStringLiteral("<!--"), end + 3);
    }
    return outsideComment;
}

} // namespace

// syntaxFormats returns the syntax colors of a line of text in language, in
// the order to apply them, later ones over earlier ones (RSP-034, HTTP-031).
// state holds the state of the previous line and receives that of this line.
QList<SyntaxFormat> syntaxFormats(const QString &text, Language language, int *state) {
    QList<SyntaxFormat> formats;
    switch (language) {
    case Language::Json:
        addJsonFormats(formats, text);
        *state = outsideComment;
        break;
    case Language::Xml:
        *state = addXmlFormats(formats, text, *state);
        break;
    case Language::Text:
        *state = outsideComment;
        break;
    }
    return formats;
}

// templateSpans asks Go for the highlighted spans of text. Text without an
// opening cannot hold an expression and is not passed to Go.
QList<TemplateSpan> templateSpans(const QString &text) {
    QList<TemplateSpan> spans;
    if (!text.contains(QLatin1String("{{"))) {
        return spans;
    }
    QByteArray data = text.toUtf8();
    size_t length = 0;
    char *result = bridgeTemplateSpans(data.data(), static_cast<size_t>(data.size()), &length);
    const QJsonArray entries = QJsonDocument::fromJson(QByteArray(result, static_cast<qsizetype>(length))).array();
    std::free(result);
    for (const QJsonValue &value : entries) {
        const QJsonObject entry = value.toObject();
        spans.append({entry[QStringLiteral("start")].toInt(), entry[QStringLiteral("length")].toInt(), entry[QStringLiteral("kind")].toString()});
    }
    return spans;
}

// templateHover asks Go what to show for the expression at position of text.
QString templateHover(const QString &text, int position) {
    if (!text.contains(QLatin1String("{{"))) {
        return {};
    }
    QByteArray data = text.toUtf8();
    size_t length = 0;
    char *result = bridgeTemplateHover(data.data(), static_cast<size_t>(data.size()), position, &length);
    const QString hover = QString::fromUtf8(result, static_cast<qsizetype>(length));
    std::free(result);
    return hover;
}

// templateCompletions asks Go for the completions at position of text and
// stores where the replaced text starts in start.
QList<Completion> templateCompletions(const QString &text, int position, int *start) {
    QByteArray data = text.toUtf8();
    size_t length = 0;
    char *result = bridgeTemplateCompletions(data.data(), static_cast<size_t>(data.size()), position, &length);
    const QJsonObject answer = QJsonDocument::fromJson(QByteArray(result, static_cast<qsizetype>(length))).object();
    std::free(result);
    *start = answer[QStringLiteral("start")].toInt();
    QList<Completion> items;
    for (const QJsonValue &value : answer[QStringLiteral("items")].toArray()) {
        const QJsonObject item = value.toObject();
        items.append({item[QStringLiteral("label")].toString(), item[QStringLiteral("text")].toString()});
    }
    return items;
}

// spanFormat returns the format of a highlighted span: expressions in the key
// color, undefined references and syntax errors underlined (TPL-008,
// TPL-009, TPL-014).
QTextCharFormat spanFormat(const TemplateSpan &span) {
    QTextCharFormat format;
    format.setForeground(span.kind == QLatin1String("error") ? errorColor() : highlightColors().key);
    if (span.kind != QLatin1String("expression")) {
        format.setUnderlineStyle(QTextCharFormat::WaveUnderline);
        format.setUnderlineColor(errorColor());
    }
    return format;
}

Language languageFromName(const QString &name) {
    if (name == QLatin1String("json")) {
        return Language::Json;
    }
    if (name == QLatin1String("xml")) {
        return Language::Xml;
    }
    return Language::Text;
}

} // namespace bridge_internal
