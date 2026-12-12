//go:build desktop && (windows || linux)

package workspacehost

import "github.com/wailsapp/wails/v3/pkg/application"

type desktopLabels struct {
	open, disconnect, probe, quit, shelf       string
	file, files, received, destination, folder string
	probeError, pending                        string
}

var desktopLocales = map[string]desktopLabels{
	"ko": {
		pending: "새 버전 대기",
		open:    "열기", disconnect: "연결 해제", probe: "PIN 창 입력 시험", quit: "관리 앱 종료 · 에이전트 유지", shelf: "빠른 실행 · 보관함",
		file: "보낼 파일 선택", files: "보낼 파일 선택", received: "Krasis Received 폴더를 만들 위치 선택", destination: "받을 파일을 저장할 위치 선택", folder: "보낼 원본 폴더 선택",
		probeError: "PIN 창 입력 시험을 시작하지 못했습니다. 설치 파일과 관리자 권한을 확인하세요.",
	},
	"en": {
		pending: "Update pending",
		open:    "Open", disconnect: "Disconnect", probe: "PIN input test", quit: "Quit UI · Keep agent running", shelf: "Quick actions · Shelf",
		file: "Choose a file to send", files: "Choose files to send", received: "Choose where to create the Krasis Received folder", destination: "Choose where to save these files", folder: "Select the source folder",
		probeError: "Could not start the PIN input test. Check the installation files and administrator permissions.",
	},
	"zh-Hans": {
		pending: "更新待安装",
		open:    "打开", disconnect: "断开连接", probe: "PIN 窗口输入测试", quit: "退出界面 · 保持代理运行", shelf: "快速操作 · 收藏夹",
		file: "选择要发送的文件", files: "选择要发送的文件", received: "选择创建 Krasis Received 文件夹的位置", destination: "选择文件保存位置", folder: "选择要发送的源文件夹",
		probeError: "无法启动 PIN 输入测试。请检查安装文件和管理员权限。",
	},
	"hi": {
		pending: "अपडेट लंबित है",
		open:    "खोलें", disconnect: "डिस्कनेक्ट करें", probe: "PIN इनपुट परीक्षण", quit: "ऐप बंद करें · एजेंट चालू रखें", shelf: "त्वरित क्रियाएँ · संग्रह",
		file: "भेजने के लिए फ़ाइल चुनें", files: "भेजने के लिए फ़ाइलें चुनें", received: "Krasis Received फ़ोल्डर बनाने की जगह चुनें", destination: "फ़ाइलें सहेजने की जगह चुनें", folder: "स्रोत फ़ोल्डर चुनें",
		probeError: "PIN इनपुट परीक्षण शुरू नहीं हुआ। इंस्टॉलेशन फ़ाइलें और एडमिन अनुमतियाँ जाँचें।",
	},
	"es": {
		pending: "Actualización pendiente",
		open:    "Abrir", disconnect: "Desconectar", probe: "Prueba de entrada del PIN", quit: "Cerrar interfaz · Mantener activo el agente", shelf: "Acciones rápidas · Colección",
		file: "Elige un archivo para enviar", files: "Elige archivos para enviar", received: "Elige dónde crear la carpeta Krasis Received", destination: "Elige dónde guardar los archivos", folder: "Elige la carpeta de origen",
		probeError: "No se pudo iniciar la prueba del PIN. Revisa los archivos de instalación y los permisos de administrador.",
	},
	"fr": {
		pending: "Mise à jour en attente",
		open:    "Ouvrir", disconnect: "Déconnecter", probe: "Test de saisie du PIN", quit: "Quitter l’interface · Laisser l’agent actif", shelf: "Actions rapides · Collection",
		file: "Choisir un fichier à envoyer", files: "Choisir les fichiers à envoyer", received: "Choisir où créer le dossier Krasis Received", destination: "Choisir où enregistrer ces fichiers", folder: "Choisir le dossier source",
		probeError: "Impossible de démarrer le test du PIN. Vérifiez les fichiers d’installation et les droits d’administration.",
	},
}

func dialogLabels(locale string) desktopLabels {
	if labels, ok := desktopLocales[locale]; ok {
		return labels
	}
	return desktopLocales["en"]
}

// Only a supported identifier crosses the bridge. Native code owns labels and actions.
func (s *WorkspaceService) SetTrayLocale(locale string) bool {
	labels, ok := desktopLocales[locale]
	if !ok || s.updateTrayLabels == nil {
		return false
	}
	application.InvokeSync(func() { s.updateTrayLabels(labels) })
	return true
}
