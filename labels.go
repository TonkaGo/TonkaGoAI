package tonkagoai

import "strings"

// Labels implements tonkago.LabelProvider: the texts declared in
// manifest.go, permissions.go, integration.go and images_api.go are
// English; the studio shows them in the language of the user.
func (b *aiBundle) Labels() map[string]map[string]string {
	out := map[string]map[string]string{"de": {}, "fr": {}, "it": {}, "es": {}}
	for text, row := range aiLabels {
		for index, language := range []string{"de", "fr", "it", "es"} {
			out[language][text] = row[index]
		}
	}
	return out
}

// translateLabel returns one label for the bundle's own pages.
func translateLabel(language, text string) string {
	base, _, _ := strings.Cut(strings.ToLower(language), "-")
	index, ok := map[string]int{"de": 0, "fr": 1, "it": 2, "es": 3}[base]
	if row, known := aiLabels[text]; ok && known {
		return row[index]
	}
	return text
}

// aiLabels: English text -> German, French, Italian, Spanish.
var aiLabels = map[string][4]string{
	// Menu and section tabs
	"AI":             {"KI", "IA", "IA", "IA"},
	"AI Studio":      {"KI Studio", "Studio IA", "Studio IA", "Estudio IA"},
	"Overview":       {"Übersicht", "Aperçu", "Panoramica", "Resumen"},
	"Providers":      {"Anbieter", "Fournisseurs", "Fornitori", "Proveedores"},
	"Translation":    {"Übersetzung", "Traduction", "Traduzione", "Traducción"},
	"Page builder":   {"Seitenbau", "Création de pages", "Creazione pagine", "Creación de páginas"},
	"Page check":     {"Seitenprüfung", "Contrôle des pages", "Controllo pagine", "Revisión de páginas"},
	"Automations":    {"Automatisierungen", "Automatisations", "Automazioni", "Automatizaciones"},
	"Usage & limits": {"Verbrauch & Limits", "Consommation et limites", "Consumo e limiti", "Consumo y límites"},

	"AI bundle: translation, content generation, site checks and automations": {
		"KI-Bundle: Übersetzung, Inhalte, Seitenprüfung und Automatisierungen",
		"Bundle IA : traduction, contenus, contrôle du site et automatisations",
		"Bundle IA: traduzione, contenuti, controllo del sito e automazioni",
		"Bundle de IA: traducción, contenidos, revisión del sitio y automatizaciones"},

	// Page, object and text actions
	"Translate page with AI":   {"Seite mit KI übersetzen", "Traduire la page avec l'IA", "Traduci la pagina con l'IA", "Traducir la página con IA"},
	"Check page with AI":       {"Seite mit KI prüfen", "Contrôler la page avec l'IA", "Controlla la pagina con l'IA", "Revisar la página con IA"},
	"Translate object with AI": {"Objekt mit KI übersetzen", "Traduire l'objet avec l'IA", "Traduci l'oggetto con l'IA", "Traducir el objeto con IA"},
	"Check object with AI":     {"Objekt mit KI prüfen", "Contrôler l'objet avec l'IA", "Controlla l'oggetto con l'IA", "Revisar el objeto con IA"},
	"Rewrite":                  {"Umschreiben", "Reformuler", "Riscrivi", "Reescribir"},
	"Correct":                  {"Korrigieren", "Corriger", "Correggi", "Corregir"},
	"Shorten":                  {"Kürzen", "Raccourcir", "Accorcia", "Acortar"},
	"Extend":                   {"Erweitern", "Développer", "Amplia", "Ampliar"},
	"Generate text":            {"Text generieren", "Générer du texte", "Genera testo", "Generar texto"},

	// Assistant in the page editor
	"AI assistant":  {"KI-Assistent", "Assistant IA", "Assistente IA", "Asistente de IA"},
	"Content":       {"Inhalte", "Contenus", "Contenuti", "Contenidos"},
	"Design & code": {"Design & Code", "Design et code", "Design e codice", "Diseño y código"},
	"Describe the page or the next change. The AI develops the blocks of the chosen area further (draft); existing content stays unless you ask to replace it. It creates content only, no code.": {
		"Beschreibe die Seite oder die nächste Änderung. Die KI entwickelt die Blöcke des gewählten Bereichs weiter (Entwurf); Bestehendes bleibt, ausser du verlangst das Ersetzen. Sie erzeugt nur Inhalte, keinen Code.",
		"Décrivez la page ou la prochaine modification. L'IA développe les blocs de la zone choisie (brouillon) ; le contenu existant reste, sauf demande de remplacement. Elle crée uniquement du contenu, pas de code.",
		"Descrivi la pagina o la prossima modifica. L'IA sviluppa i blocchi dell'area scelta (bozza); il contenuto esistente resta, salvo richiesta di sostituzione. Crea solo contenuti, nessun codice.",
		"Describe la página o el siguiente cambio. La IA desarrolla los bloques del área elegida (borrador); el contenido existente se conserva salvo que pidas sustituirlo. Solo crea contenido, no código."},
	"Layout, templates, CSS/JS, assets and bricks. The AI creates a reviewed proposal; only “Apply” changes files. Controllers and frontend sources are offered as downloads. No access to core, studio or other folders.": {
		"Layout, Templates, CSS/JS, Assets und Bricks. Die KI erstellt einen geprüften Vorschlag; erst „Übernehmen“ ändert Dateien. Controller und Frontend-Quellen gibt es nur als Download. Kein Zugriff auf Core, Studio oder andere Ordner.",
		"Layout, modèles, CSS/JS, assets et briques. L'IA crée une proposition vérifiée ; seul « Appliquer » modifie des fichiers. Contrôleurs et sources frontend uniquement en téléchargement. Aucun accès au core, au studio ou à d'autres dossiers.",
		"Layout, template, CSS/JS, asset e brick. L'IA crea una proposta verificata; solo «Applica» modifica i file. Controller e sorgenti frontend solo come download. Nessun accesso a core, studio o altre cartelle.",
		"Layout, plantillas, CSS/JS, assets y bricks. La IA crea una propuesta revisada; solo «Aplicar» cambia archivos. Controladores y fuentes del frontend solo como descarga. Sin acceso al core, al studio ni a otras carpetas."},
	"e.g. “Make the header dark with a yellow accent” or “New brick teaser with image, title and button”": {
		"z. B. „Mach den Header dunkel mit gelbem Akzent“ oder „Neuer Brick Teaser mit Bild, Titel und Button“",
		"p. ex. « En-tête sombre avec accent jaune » ou « Nouvelle brique teaser avec image, titre et bouton »",
		"ad es. «Header scuro con accento giallo» o «Nuovo brick teaser con immagine, titolo e pulsante»",
		"p. ej. «Cabecera oscura con acento amarillo» o «Nuevo brick teaser con imagen, título y botón»"},

	// Image editor
	"Edit the image with text prompts": {"Bild per Text mit KI bearbeiten", "Modifier l'image par texte avec l'IA", "Modifica l'immagine con testo e IA", "Editar la imagen con texto e IA"},
	"What should change? e.g. “Bluer sky, remove the person on the right”": {
		"Was soll sich ändern? z. B. „Himmel blauer, Person rechts entfernen“",
		"Que faut-il modifier ? p. ex. « Ciel plus bleu, supprimer la personne à droite »",
		"Cosa deve cambiare? ad es. «Cielo più blu, rimuovi la persona a destra»",
		"¿Qué debe cambiar? p. ej. «Cielo más azul, quitar a la persona de la derecha»"},
	"Improve quality":    {"Qualität verbessern", "Améliorer la qualité", "Migliora la qualità", "Mejorar la calidad"},
	"Remove marked area": {"Markiertes entfernen", "Supprimer la zone marquée", "Rimuovi l'area selezionata", "Quitar la zona marcada"},
	"Replace background": {"Hintergrund ersetzen", "Remplacer l'arrière-plan", "Sostituisci lo sfondo", "Reemplazar el fondo"},
	"Blur background":    {"Hintergrund weichzeichnen", "Flouter l'arrière-plan", "Sfoca lo sfondo", "Desenfocar el fondo"},

	// Rights
	"Manage AI completely": {"KI vollständig verwalten", "Gérer entièrement l'IA", "Gestire completamente l'IA", "Gestionar la IA por completo"},
	"All AI functions, usage of all users and limits. Code additionally needs admin rights while the code lock is active.": {
		"Alle KI-Funktionen, Verbrauch aller Benutzer und Limits. Code nur zusätzlich mit Admin-Recht, solange die Code-Sperre aktiv ist.",
		"Toutes les fonctions IA, consommation de tous les utilisateurs et limites. Le code exige en plus des droits d'administrateur tant que le verrou est actif.",
		"Tutte le funzioni IA, consumo di tutti gli utenti e limiti. Il codice richiede anche diritti di amministratore finché il blocco è attivo.",
		"Todas las funciones de IA, consumo de todos los usuarios y límites. El código requiere además derechos de administrador mientras el bloqueo esté activo."},
	"Manage AI providers": {"KI-Anbieter verwalten", "Gérer les fournisseurs d'IA", "Gestire i fornitori IA", "Gestionar proveedores de IA"},
	"Set up and test providers, models and API keys.": {
		"Anbieter, Modelle und API-Keys einrichten und testen.", "Configurer et tester fournisseurs, modèles et clés API.",
		"Configurare e testare fornitori, modelli e chiavi API.", "Configurar y probar proveedores, modelos y claves API."},
	"Translate with AI": {"Mit KI übersetzen", "Traduire avec l'IA", "Tradurre con l'IA", "Traducir con IA"},
	"Translate pages, objects and texts.": {
		"Seiten, Objekte und Texte übersetzen lassen.", "Traduire pages, objets et textes.",
		"Tradurre pagine, oggetti e testi.", "Traducir páginas, objetos y textos."},
	"Write content with AI": {"Inhalte mit KI schreiben", "Rédiger des contenus avec l'IA", "Scrivere contenuti con l'IA", "Escribir contenidos con IA"},
	"Rewrite, shorten, extend and generate texts and fill pages with content. No code.": {
		"Texte umschreiben, kürzen, erweitern, generieren und Seiten mit Inhalten füllen. Kein Code.",
		"Reformuler, raccourcir, développer et générer des textes et remplir des pages. Pas de code.",
		"Riscrivere, accorciare, ampliare e generare testi e riempire pagine. Nessun codice.",
		"Reescribir, acortar, ampliar y generar textos y llenar páginas. Sin código."},
	"Check pages with AI": {"Seiten mit KI prüfen", "Contrôler les pages avec l'IA", "Controllare le pagine con l'IA", "Revisar páginas con IA"},
	"Page check and checks of single pages and objects.": {
		"Seitenprüfung und Prüfen einzelner Seiten und Objekte.", "Contrôle du site et de pages ou objets individuels.",
		"Controllo del sito e di singole pagine e oggetti.", "Revisión del sitio y de páginas y objetos concretos."},
	"AI automations": {"KI-Automationen", "Automatisations IA", "Automazioni IA", "Automatizaciones de IA"},
	"Create, edit and start automations.": {
		"Automationen anlegen, bearbeiten und starten.", "Créer, modifier et lancer des automatisations.",
		"Creare, modificare e avviare automazioni.", "Crear, editar e iniciar automatizaciones."},
	"Edit images with AI": {"Bilder mit KI bearbeiten", "Modifier des images avec l'IA", "Modificare immagini con l'IA", "Editar imágenes con IA"},
	"AI tool in the image editor (saving also needs the save right on the asset).": {
		"KI-Werkzeug im Bild-Editor (speichern braucht zusätzlich das Speichern-Recht auf das Asset).",
		"Outil IA de l'éditeur d'images (enregistrer exige aussi le droit d'enregistrement sur l'asset).",
		"Strumento IA nell'editor di immagini (per salvare serve anche il diritto di salvataggio sull'asset).",
		"Herramienta de IA del editor de imágenes (guardar requiere además el derecho de guardado del asset)."},
	"Load external images with AI": {"Externe Bilder mit KI laden", "Charger des images externes avec l'IA", "Caricare immagini esterne con l'IA", "Cargar imágenes externas con IA"},
	"The page assistant may search free images (Openverse, Wikimedia Commons) or load image addresses from the request and create them as assets with copyright. Also needs the rights to upload and create assets.": {
		"Der Seitenassistent darf freie Bilder suchen (Openverse, Wikimedia Commons) oder Bildadressen aus dem Auftrag laden und als Assets mit Copyright anlegen. Nötig sind auch die Rechte zum Hochladen und Erstellen von Assets.",
		"L'assistant de page peut chercher des images libres (Openverse, Wikimedia Commons) ou charger des adresses d'images de la demande et les créer comme assets avec copyright. Les droits d'envoi et de création d'assets sont aussi nécessaires.",
		"L'assistente di pagina può cercare immagini libere (Openverse, Wikimedia Commons) o caricare indirizzi di immagini dalla richiesta e crearle come asset con copyright. Servono anche i diritti di caricare e creare asset.",
		"El asistente de página puede buscar imágenes libres (Openverse, Wikimedia Commons) o cargar direcciones de imágenes de la petición y crearlas como assets con copyright. También hacen falta los derechos de subir y crear assets."},
	"Write code with AI": {"Code mit KI schreiben", "Écrire du code avec l'IA", "Scrivere codice con l'IA", "Escribir código con IA"},
	"Let the AI create layout, page templates, theme CSS/JS and bricks. Only for admins while the code lock is active.": {
		"Layout, Seiten-Templates, Theme-CSS/JS und Bricks von der KI erzeugen lassen. Bei aktiver Code-Sperre nur für Admins.",
		"Faire créer layout, modèles de page, CSS/JS du thème et briques par l'IA. Réservé aux administrateurs tant que le verrou est actif.",
		"Far creare all'IA layout, template di pagina, CSS/JS del tema e brick. Solo per amministratori finché il blocco è attivo.",
		"Dejar que la IA cree layout, plantillas de página, CSS/JS del tema y bricks. Solo para administradores mientras el bloqueo esté activo."},
}
