package handler

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"ai/services"

	pdf "github.com/ledongthuc/pdf"
)

const (
	maxTemplateDocuments   = 3
	maxTemplateDocumentRaw = 5 << 20
	maxTemplateUploadRaw   = 16 << 20
	maxTemplateTextRunes   = 24000
	maxTemplateTextBytes   = 4 << 20
)

type templateDocument struct {
	Name       string `json:"name"`
	Text       string `json:"text"`
	Characters int    `json:"characters,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// ExtractQuotationTemplateDocuments reads reference files in memory. It does
// not persist uploads or call an AI provider; the browser explicitly sends the
// extracted text with a later chat request.
func (h *Handler) ExtractQuotationTemplateDocuments(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTemplateUploadRaw)
	reader, err := r.MultipartReader()
	if err != nil {
		services.Error(w, r, services.BadRequest("Upload documents using multipart form data"))
		return
	}
	documents := make([]templateDocument, 0, maxTemplateDocuments)
	for {
		part, nextErr := reader.NextPart()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			services.Error(w, r, providerError(http.StatusRequestEntityTooLarge, "upload_too_large", "The upload is too large. Add up to three files, each no larger than 5 MB."))
			return
		}
		if part.FormName() != "documents" {
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 32<<10))
			continue
		}
		if len(documents) >= maxTemplateDocuments {
			services.Error(w, r, services.BadRequest("Add at most three reference documents"))
			return
		}
		name := cleanDocumentName(part.FileName())
		raw, readErr := io.ReadAll(io.LimitReader(part, maxTemplateDocumentRaw+1))
		if readErr != nil || len(raw) > maxTemplateDocumentRaw {
			services.Error(w, r, providerError(http.StatusRequestEntityTooLarge, "document_too_large", "Each reference document must be 5 MB or smaller"))
			return
		}
		text, truncated, extractErr := extractTemplateDocument(name, raw)
		if extractErr != nil {
			services.Error(w, r, services.BadRequest(extractErr.Error()))
			return
		}
		documents = append(documents, templateDocument{
			Name: name, Text: text, Characters: utf8.RuneCountInString(text), Truncated: truncated,
		})
	}
	if len(documents) == 0 {
		services.Error(w, r, services.BadRequest("Choose at least one PDF, DOCX, TXT, MD or CSV document"))
		return
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": documents})
}

func cleanDocumentName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if utf8.RuneCountInString(name) > 180 {
		runes := []rune(name)
		name = string(runes[:180])
	}
	return name
}

func extractTemplateDocument(name string, raw []byte) (string, bool, error) {
	if len(raw) == 0 {
		return "", false, fmt.Errorf("%s is empty", name)
	}
	var text string
	var err error
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".md", ".csv":
		if !utf8.Valid(raw) {
			return "", false, fmt.Errorf("%s is not valid UTF-8 text", name)
		}
		text = string(raw)
	case ".docx":
		text, err = extractDOCXText(raw)
	case ".pdf":
		text, err = extractPDFText(raw)
	default:
		return "", false, fmt.Errorf("%s is unsupported. Use PDF, DOCX, TXT, MD or CSV", name)
	}
	if err != nil {
		return "", false, fmt.Errorf("could not read %s: %w", name, err)
	}
	text = normalizeDocumentText(text)
	if text == "" {
		return "", false, fmt.Errorf("no selectable text was found in %s. Use a text-based PDF, DOCX or plain-text file", name)
	}
	truncated := false
	if utf8.RuneCountInString(text) > maxTemplateTextRunes {
		text = strings.TrimSpace(string([]rune(text)[:maxTemplateTextRunes]))
		truncated = true
	}
	return text, truncated, nil
}

func extractPDFText(raw []byte) (string, error) {
	reader, err := pdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("the PDF is invalid, encrypted or damaged")
	}
	plain, err := reader.GetPlainText()
	if err != nil {
		return "", fmt.Errorf("the PDF text could not be extracted")
	}
	text, err := io.ReadAll(io.LimitReader(plain, maxTemplateTextBytes))
	if err != nil {
		return "", fmt.Errorf("the PDF text could not be read")
	}
	return string(text), nil
}

func extractDOCXText(raw []byte) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("the DOCX package is invalid or damaged")
	}
	files := make([]*zip.File, 0, 7)
	var total uint64
	for _, file := range archive.File {
		name := strings.ToLower(file.Name)
		if name == "word/document.xml" || strings.HasPrefix(name, "word/header") || strings.HasPrefix(name, "word/footer") {
			if !strings.HasSuffix(name, ".xml") {
				continue
			}
			files = append(files, file)
			total += file.UncompressedSize64
		}
	}
	if len(files) == 0 || len(files) > 12 || total > 16<<20 {
		return "", fmt.Errorf("the DOCX content is missing or too complex")
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Name == "word/document.xml" {
			return true
		}
		if files[j].Name == "word/document.xml" {
			return false
		}
		return files[i].Name < files[j].Name
	})
	var output strings.Builder
	for _, file := range files {
		if file.UncompressedSize64 > 8<<20 {
			return "", fmt.Errorf("a DOCX text section is too large")
		}
		content, openErr := file.Open()
		if openErr != nil {
			return "", fmt.Errorf("a DOCX text section could not be opened")
		}
		textErr := decodeDOCXXML(io.LimitReader(content, 8<<20), &output)
		_ = content.Close()
		if textErr != nil {
			return "", fmt.Errorf("the DOCX text is unreadable")
		}
		output.WriteString("\n")
	}
	return output.String(), nil
}

func decodeDOCXXML(input io.Reader, output *strings.Builder) error {
	decoder := xml.NewDecoder(input)
	textDepth := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "t":
				textDepth++
			case "tab":
				output.WriteByte('\t')
			case "br", "cr":
				output.WriteByte('\n')
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t":
				if textDepth > 0 {
					textDepth--
				}
			case "p":
				output.WriteByte('\n')
			}
		case xml.CharData:
			if textDepth > 0 {
				output.Write([]byte(value))
			}
		}
	}
}

func normalizeDocumentText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 32 {
			return r
		}
		return -1
	}, text)
	lines := strings.Split(text, "\n")
	for index := range lines {
		lines[index] = strings.TrimSpace(lines[index])
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
