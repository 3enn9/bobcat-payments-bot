package codexagent

import (
	"archive/zip"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxContractBytes = 64 << 20
	maxContractText  = 4 << 20
	contractChunk    = 8000
)

func contractPath(name string) bool {
	parts := strings.Split(name, "/")
	if !fs.ValidPath(name) || strings.Contains(name, "\\") || len(parts) < 3 {
		return false
	}
	if strings.HasPrefix(parts[len(parts)-1], "~$") {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf", ".docx":
	default:
		return false
	}
	for _, part := range parts[1 : len(parts)-1] {
		if strings.EqualFold(part, "Договора") || strings.EqualFold(part, "Договоры") {
			return true
		}
	}
	return false
}

func ListContracts(query string) (string, error) {
	root, err := os.OpenRoot(filepath.Join(workbookRoot, "прочее"))
	if err != nil {
		return "", fmt.Errorf("папка договоров недоступна: %w", err)
	}
	defer root.Close()
	words := strings.Fields(strings.ToLower(query))
	files := make([]string, 0)
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || !contractPath(name) {
			return nil
		}
		for _, word := range words {
			if !strings.Contains(strings.ToLower(name), word) {
				return nil
			}
		}
		files = append(files, name)
		return nil
	})
	if err != nil {
		return "", err
	}
	truncated := len(files) > 200
	if truncated {
		files = files[:200]
	}
	result, err := json.Marshal(map[string]any{"files": files, "truncated": truncated})
	return string(result), err
}

func ReadContract(name string, offset int) (string, error) {
	if !contractPath(name) || offset < 0 {
		return "", fmt.Errorf("укажи путь из contract_files и неотрицательное смещение")
	}
	root, err := os.OpenRoot(filepath.Join(workbookRoot, "прочее"))
	if err != nil {
		return "", err
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxContractBytes {
		return "", fmt.Errorf("поддерживаются обычные файлы до 64 МБ")
	}

	var data []byte
	if strings.EqualFold(filepath.Ext(name), ".pdf") {
		data, err = extractContractPDF(file)
	} else {
		data, err = extractContractDOCX(file, info.Size())
	}
	if err != nil {
		return "", err
	}
	if len(data) > maxContractText {
		return "", fmt.Errorf("извлечённый текст превысил 4 МБ")
	}
	body := []rune(strings.TrimSpace(string(data)))
	if len(body) == 0 {
		return "", fmt.Errorf("текст не найден, для скана нужно распознавание OCR")
	}
	if offset >= len(body) {
		return "", fmt.Errorf("смещение за пределами текста")
	}
	end := min(offset+contractChunk, len(body))
	result := map[string]any{"file": name, "text": string(body[offset:end])}
	if end < len(body) {
		result["next_offset"] = end
	}
	out, err := json.Marshal(result)
	return string(out), err
}

func extractContractPDF(file *os.File) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-enc", "UTF-8", "-", "-")
	cmd.Stdin = file
	output, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(output, maxContractText+1))
	if readErr != nil || len(data) > maxContractText {
		cancel()
		_ = cmd.Wait()
		return data, readErr
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("не удалось извлечь текст PDF: %w", err)
	}
	return data, nil
}

func extractContractDOCX(file *os.File, size int64) ([]byte, error) {
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return nil, err
	}
	for _, entry := range archive.File {
		if entry.Name != "word/document.xml" {
			continue
		}
		if entry.UncompressedSize64 > 16<<20 {
			return nil, fmt.Errorf("текстовый раздел DOCX превышает 16 МБ")
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return contractXMLText(io.LimitReader(reader, 16<<20))
	}
	return nil, fmt.Errorf("текстовый раздел DOCX отсутствует")
}

func contractXMLText(reader io.Reader) ([]byte, error) {
	decoder := xml.NewDecoder(reader)
	var text strings.Builder
	const word = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	for text.Len() <= maxContractText {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch tag := token.(type) {
		case xml.StartElement:
			if tag.Name.Space != word {
				continue
			}
			switch tag.Name.Local {
			case "t":
				var value string
				if err := decoder.DecodeElement(&value, &tag); err != nil {
					return nil, err
				}
				text.WriteString(value)
			case "br", "cr":
				text.WriteByte('\n')
			case "tab":
				text.WriteByte('\t')
			}
		case xml.EndElement:
			if tag.Name.Space == word {
				switch tag.Name.Local {
				case "p", "tr":
					text.WriteByte('\n')
				case "tc":
					text.WriteByte('\t')
				}
			}
		}
	}
	return []byte(text.String()), nil
}
