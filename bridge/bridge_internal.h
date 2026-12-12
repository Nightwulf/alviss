#ifndef ALVISS_BRIDGE_INTERNAL_H
#define ALVISS_BRIDGE_INTERNAL_H

#include <QColor>
#include <QJsonArray>
#include <QJsonObject>
#include <QList>
#include <QPointer>
#include <QString>

#include <cstddef>

class QAction;
class QBoxLayout;
class QCheckBox;
class QComboBox;
class QDialog;
class QHBoxLayout;
class QLabel;
class QLineEdit;
class QListWidget;
class QListWidgetItem;
class QMainWindow;
class QMenu;
class QPlainTextEdit;
class QPushButton;
class QSpinBox;
class QSplitter;
class QStackedWidget;
class QStandardItemModel;
class QTabWidget;
class QTableWidget;
class QTableWidgetItem;
class QTextCharFormat;
class QTimer;
class QToolButton;
class QTreeView;
class QTreeWidget;
class QWidget;

namespace bridge_internal {

class ElidedLabel;
class TemplateEdit;

enum class Language { Text, Json, Xml };

// HighlightColors are the syntax highlighting colors of the response view.
struct HighlightColors {
    QColor key;
    QColor string;
    QColor number;
    QColor literal;
    QColor comment;
};

// SyntaxFormat is a part of a line in a syntax color.
struct SyntaxFormat {
    qsizetype start = 0;
    qsizetype length = 0;
    QColor color;
};

// TemplateSpan is a highlighted part of a template, see bridgeTemplateSpans.
struct TemplateSpan {
    int start = 0;
    int length = 0;
    QString kind;
};

// Completion is a completion offered by bridgeTemplateCompletions.
struct Completion {
    QString label;
    QString text;
};

class ResponseView;

struct Actions {
    QAction *newWorkspace = nullptr;
    QAction *openWorkspace = nullptr;
    QAction *save = nullptr;
    QAction *closeWorkspace = nullptr;
    QMenu *import = nullptr;
    QAction *importBruno = nullptr;
    QAction *quit = nullptr;
    QAction *newAPI = nullptr;
    QAction *newChain = nullptr;
    QAction *runChain = nullptr;
    QAction *newRequest = nullptr;
    QAction *rename = nullptr;
    QAction *duplicate = nullptr;
    QAction *remove = nullptr;
    QAction *newVariable = nullptr;
    QAction *newEnvironment = nullptr;
    QAction *send = nullptr;
    QAction *cancel = nullptr;
    QAction *saveBody = nullptr;
};

class AuthEditor;

class SendingOverlay;

struct Views {
    QSplitter *columns = nullptr;
    QTreeView *workspaceTree = nullptr;
    QStandardItemModel *workspaceModel = nullptr;
    bool workspaceOpen = false;
    bool workspaceReadOnly = false;
    bool workspaceModified = false;
    QString workspaceTitle;
    // The environment selector shows the environments of environmentAPI.
    QComboBox *environmentSelector = nullptr;
    QHBoxLayout *environmentRow = nullptr;
    QString environmentAPI;
    ElidedLabel *editorTitle = nullptr;
    QStackedWidget *editors = nullptr;
    QWidget *editor = nullptr;
    // loadingRequest, loadingAPI and loadingChain suppress change
    // notifications while the bridge fills the editors.
    bool loadingRequest = false;
    bool loadingAPI = false;
    bool loadingChain = false;
    bool requestLoaded = false;
    bool sending = false;
    QComboBox *method = nullptr;
    // composedURL shows the URL the request is sent to; url edits the path.
    QLineEdit *composedURL = nullptr;
    TemplateEdit *url = nullptr;
    QPushButton *send = nullptr;
    QPushButton *cancel = nullptr;
    // sendingOverlay lies over the response column while sending (MET-013).
    SendingOverlay *sendingOverlay = nullptr;
    QTableWidget *query = nullptr;
    QTableWidget *headers = nullptr;
    QTableWidget *requestInherited = nullptr;
    AuthEditor *requestAuth = nullptr;
    AuthEditor *apiAuth = nullptr;
    QComboBox *bodyType = nullptr;
    QStackedWidget *bodyPages = nullptr;
    TemplateEdit *requestBody = nullptr;
    QTableWidget *formFields = nullptr;
    QTableWidget *parts = nullptr;
    QLineEdit *binaryPath = nullptr;
    // The API editor shows apiID; apiEnvironments holds the environments as
    // last shown or edited.
    QString apiID;
    QString apiEnvironmentID;
    QJsonArray apiEnvironments;
    QListWidget *environmentList = nullptr;
    QPushButton *renameEnvironment = nullptr;
    QPushButton *deleteEnvironment = nullptr;
    QCheckBox *environmentProtected = nullptr;
    TemplateEdit *environmentBaseURL = nullptr;
    // environmentBaseURLProblem states why the base URL is invalid
    // (ENV-016, ENV-017).
    QLabel *environmentBaseURLProblem = nullptr;
    // baseURLEnvironment is the environment whose base URL field has the
    // focus, so that leaving it completes the base URL of that environment
    // even if another environment is selected meanwhile (ENV-015).
    QString baseURLEnvironment;
    QTableWidget *environmentValues = nullptr;
    QTableWidget *environmentHeaders = nullptr;
    // apiSecrets holds the declared secrets, secretStates whether they have
    // values per environment, revealedSecret the secret shown unmasked.
    QJsonArray apiSecrets;
    // The settings of the API (HTTP-010, HTTP-011, HTTP-015, HTTP-017).
    QSpinBox *apiTimeout = nullptr;
    QCheckBox *apiFollowRedirects = nullptr;
    QSpinBox *apiMaxRedirects = nullptr;
    QCheckBox *apiCookies = nullptr;
    QLineEdit *apiProxy = nullptr;
    QPushButton *clearCookies = nullptr;
    // The TLS settings of the environment (HTTP-012 to HTTP-014).
    QCheckBox *tlsVerify = nullptr;
    QPlainTextEdit *tlsCAFiles = nullptr;
    QLineEdit *tlsCertFile = nullptr;
    QLineEdit *tlsKeyFile = nullptr;
    QComboBox *tlsKeySecret = nullptr;
    QLabel *tlsInherited = nullptr;
    // insecureIndicator shows in the status bar that TLS verification is
    // disabled in the active environment (HTTP-013).
    QLabel *insecureIndicator = nullptr;
    QJsonObject secretStates;
    bool secretsAvailable = false;
    QString revealedSecret;
    QTableWidget *environmentSecrets = nullptr;
    QPushButton *revealSecret = nullptr;
    QPushButton *clearSecret = nullptr;
    QLabel *secretStatus = nullptr;
    QListWidget *secretList = nullptr;
    QListWidget *variableList = nullptr;
    QTableWidget *apiHeaders = nullptr;
    QString chainID;
    // chainSteps shows the requests of the chain as cards with the actions
    // between them (CHN-001, CHN-003); chainRequests and chainActions hold
    // them as received from Go.
    QListWidget *chainSteps = nullptr;
    QJsonArray chainRequests;
    QJsonArray chainActions;
    QPushButton *runChainButton = nullptr;
    // runPanel lists the requests of the last run of the selected chain
    // above the response view (CHN-009); runChain is that chain.
    QWidget *runPanel = nullptr;
    QTreeWidget *runList = nullptr;
    QLabel *runReason = nullptr;
    QPushButton *restartRun = nullptr;
    QString runChain;
    bool loadingRun = false;
    QPushButton *addAction = nullptr;
    QPushButton *editAction = nullptr;
    QPushButton *deleteAction = nullptr;
    // actionDialog edits one action; actionProblem states why it cannot be
    // saved (CHN-004).
    QPointer<QDialog> actionDialog;
    QLabel *actionProblem = nullptr;
    // warnBeforeExecute marks the request as requiring confirmation before
    // every sending (HTTP-026).
    QCheckBox *warnBeforeExecute = nullptr;
    // requestTabs holds query, headers, body and authentication of the
    // request; requestReadOnly is set while a request below a chain is shown
    // (CHN-015).
    QTabWidget *requestTabs = nullptr;
    bool requestReadOnly = false;
    // status shows the status or the error message of the response in at
    // most two lines (RSP-029).
    ElidedLabel *status = nullptr;
    QLabel *duration = nullptr;
    // received shows when the response was received (MET-012).
    QLabel *received = nullptr;
    QLabel *size = nullptr;
    QLabel *notice = nullptr;
    // viewAll shows the complete body; it is shown only for a body longer
    // than the displayed beginning (RSP-023 to RSP-025).
    QCheckBox *viewAll = nullptr;
    // saveBody saves the received body (RSP-014); binaryBody describes a
    // body that is not text instead of the response view (RSP-009).
    QPushButton *saveBody = nullptr;
    QLabel *binaryBody = nullptr;
    bool hasBody = false;
    ResponseView *responseView = nullptr;
    // responsePath shows the JSONPath at the cursor where paths is set
    // (RSP-027); pathTimer delays asking Go while the cursor moves.
    QLineEdit *responsePath = nullptr;
    QTimer *pathTimer = nullptr;
    bool paths = false;
    // The search bar (SRCH-001 to SRCH-011). searchSerial counts the
    // searches, searchCount is the number of matches or -1 while searching,
    // searchTotal the number of JSONPath results in the complete body if it
    // differs, searchCurrent the selected match.
    QComboBox *searchMode = nullptr;
    QLineEdit *searchField = nullptr;
    QCheckBox *matchCase = nullptr;
    QLabel *searchStatus = nullptr;
    QToolButton *previousMatch = nullptr;
    QToolButton *nextMatch = nullptr;
    QTimer *searchTimer = nullptr;
    int searchSerial = 0;
    int searchCount = 0;
    int searchTotal = 0;
    int searchCurrent = -1;
    QTableWidget *responseHeaders = nullptr;
    QTableWidget *metrics = nullptr;
    QPlainTextEdit *effectiveRequest = nullptr;
    // The indicators of the status bar (PLAT-017): responseStatus shows the
    // retained response views (PLAT-018), memoryStatus the resident memory
    // of the process (PLAT-019).
    QLabel *responseStatus = nullptr;
    QLabel *memoryStatus = nullptr;
};

constexpr int requestPage = 0;
constexpr int apiPage = 1;
constexpr int chainPage = 2;

constexpr int idRole = Qt::UserRole;
constexpr int kindRole = Qt::UserRole + 1;

extern qint64 highlightLimit;
extern QMainWindow *mainWindow;
extern Views views;
extern Actions actions;

// bridge.cpp
bool darkPalette();
HighlightColors highlightColors();
void sendCommand(const QJsonObject &command);

// highlighting.cpp
QList<SyntaxFormat> syntaxFormats(const QString &text, Language language, int *state);
QList<TemplateSpan> templateSpans(const QString &text);
QString templateHover(const QString &text, int position);
QList<Completion> templateCompletions(const QString &text, int position, int *start);
QTextCharFormat spanFormat(const TemplateSpan &span);
Language languageFromName(const QString &name);

// status_bar.cpp
void createStatusBar(QMainWindow *window);
void updateResponseStatus();

// widgets.cpp
QColor errorColor();
// createBand returns the top band of a column with content, of the same
// height in every column, so that the bands of the columns and the contents
// below them begin at the same height (PLAT-020). Widgets of content are
// added with Qt::AlignVCenter to be centered in the band.
QWidget *createBand(QBoxLayout *content);
// scrollable returns page in a scroll area without frame that fills its
// width and scrolls only once page does not fit, so that a tall page does
// not raise the minimum height of the main window (PLAT-017).
QWidget *scrollable(QWidget *page);
void markField(QWidget *widget, bool marked);
bool fieldMarked(const QWidget *widget);
QTableWidget *createRowTable();
QTableWidgetItem *checkItem(bool checked);
QTableWidgetItem *readOnlyItem(const QString &text);
QWidget *createRowEditor(QTableWidget *table);
QJsonArray rowsToJson(QTableWidget *table);
void setEditorRows(QTableWidget *table, const QJsonArray &rows);
QTableWidget *createInheritedTable();
void setInheritedRows(QTableWidget *table, const QJsonArray &rows);
QJsonArray suppressedNames(QTableWidget *table);
QWidget *createHeaderEditor(QTableWidget *own, QTableWidget *inherited);
void chooseFile(const char *target, int position);
QListWidgetItem *listItem(const QString &text, const QString &id);
QString currentID(QListWidget *list);
QTableWidget *createReadOnlyTable(const QStringList &labels);
void setRows(QTableWidget *table, const QList<QStringList> &rows);
void copyText(const QString &value, char *target, size_t capacity);
int menuEntry(QMenu *menu, int trigger);

// workspace_tree.cpp
QString selectedID();
QString selectedKind();
QString selectedName();
QWidget *createWorkspaceColumn();

// main_window.cpp
void updateActions();
QString askName(const QString &title, const QString &label, const QString &initial);

// request_editor.cpp
void requestSend();
void watchTable(QTableWidget *table, void (*changed)());
void updateBodyLanguage();
QWidget *createRequestEditor();

// api_editor.cpp
QWidget *createAPIEditor();

// chain_editor.cpp
QWidget *createChainEditor();

// response.cpp
int moveToMatch(bool backwards);
void saveResponseBody();
QString formatDuration(qint64 microseconds);
QWidget *createResponseColumn();

} // namespace bridge_internal

#endif
