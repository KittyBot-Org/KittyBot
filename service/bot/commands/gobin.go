package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// /hastebin and the Upload to hastebin message command upload text and text files to gobin, as one document with a
// file each. See https://github.com/topi314/gobin.

// defaultGobinURL is the gobin server used when none is configured.
const defaultGobinURL = "https://xgob.in"

// maxGobinFile is the largest file uploaded. Bigger ones are skipped, like files that aren't text.
const maxGobinFile = 1 << 20

// uploadMessageCommand uploads the text files of a message, or its text when it has none.
var uploadMessageCommand = discord.MessageCommandCreate{Name: "Upload to hastebin"}

// gobinFile is one file of a gobin document.
type gobinFile struct {
	Name        string
	ContentType string
	Content     []byte
}

// gobinURL is the configured gobin server, without a trailing slash.
func (c *commands) gobinURL() string {
	if base := strings.TrimRight(c.Config.Links.GobinURL, "/"); base != "" {
		return base
	}
	return defaultGobinURL
}

// uploadToGobin uploads the files as one document and returns its link.
func uploadToGobin(ctx context.Context, base string, files []gobinFile) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for i, file := range files {
		header := textproto.MIMEHeader{}
		// Gobin wants the parts as file-0, file-1, ... in order.
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file-%d"; filename=%q`, i, file.Name))
		if file.ContentType != "" {
			header.Set("Content-Type", file.ContentType)
		}
		part, err := form.CreatePart(header)
		if err != nil {
			return "", err
		}
		if _, err = part.Write(file.Content); err != nil {
			return "", err
		}
	}
	if err := form.Close(); err != nil {
		return "", err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/documents", &body)
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	response, err := webClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	var document struct {
		Key     string `json:"key"`
		Message string `json:"message"`
	}
	_ = json.NewDecoder(response.Body).Decode(&document)
	if response.StatusCode >= 300 {
		if document.Message != "" {
			return "", fmt.Errorf("gobin answered %d: %s", response.StatusCode, document.Message)
		}
		return "", fmt.Errorf("gobin answered %d", response.StatusCode)
	}
	if document.Key == "" {
		return "", errors.New("gobin did not return a key")
	}
	return base + "/" + document.Key, nil
}

// textFiles downloads the attachments that are text, skipping media, binary files and files over maxGobinFile.
// skipped counts what it left out.
func textFiles(ctx context.Context, attachments []discord.Attachment) (files []gobinFile, skipped int) {
	for _, attachment := range attachments {
		contentType := ""
		if attachment.ContentType != nil {
			contentType = *attachment.ContentType
		}
		if attachment.Size > maxGobinFile || isMedia(contentType) {
			skipped++
			continue
		}
		content, err := download(ctx, attachment.URL)
		if err != nil || !isText(content) {
			skipped++
			continue
		}
		files = append(files, gobinFile{Name: attachment.Filename, ContentType: contentType, Content: content})
	}
	return files, skipped
}

func isMedia(contentType string) bool {
	for _, prefix := range []string{"image/", "video/", "audio/"} {
		if strings.HasPrefix(contentType, prefix) {
			return true
		}
	}
	return false
}

// isText is whether content reads as text: valid UTF-8 without the NUL bytes binary files are full of.
func isText(content []byte) bool {
	return utf8.Valid(content) && !bytes.Contains(content, []byte{0})
}

// download fetches a Discord attachment, at most maxGobinFile bytes of it.
func download(ctx context.Context, url string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := webClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download answered %d", response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, maxGobinFile+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxGobinFile {
		return nil, errors.New("file too large")
	}
	return content, nil
}

// uploadReply is the answer to an upload: the link, and how many files were left out.
func uploadReply(link string, skipped int) string {
	if skipped == 0 {
		return link
	}
	return fmt.Sprintf("%s\n-# Left out %d %s that %s text or over 1 MB", link, skipped,
		plural(skipped, "file", "files"), plural(skipped, "isn't", "aren't"))
}

// OnUploadMessage uploads the message's text files, or its text when it has none.
func (c *commands) OnUploadMessage(data discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	message := data.TargetMessage()
	files, skipped := textFiles(e.Ctx, message.Attachments)
	if len(files) == 0 && strings.TrimSpace(message.Content) != "" {
		files = append(files, gobinFile{Name: "message.txt", ContentType: "text/plain; charset=utf-8", Content: []byte(message.Content)})
	}
	if len(files) == 0 {
		return e.CreateMessage(ui.CreateError("That message has no text or text files to upload"))
	}
	link, err := uploadToGobin(e.Ctx, c.gobinURL(), files)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to upload", err))
	}
	return e.CreateMessage(ui.Create(uploadReply(link, skipped)))
}

func (c *commands) OnHastebin(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	// The text can span lines, which a command option can't, so ask for it in a modal, next to files.
	return e.Modal(discord.NewModalCreate("/hastebin/"+visibility(data), "Upload to hastebin",
		discord.NewLabel("Text", discord.NewParagraphTextInput("text").WithRequired(false)),
		discord.NewLabel("Files", discord.NewFileUpload("files").WithRequired(false).WithMinValues(0).WithMaxValues(10)).
			WithDescription("Text files, uploaded next to the text"),
	))
}

func (c *commands) OnHastebinModal(e *handler.ModalEvent) error {
	var files []gobinFile
	if text := e.Data.Text("text"); strings.TrimSpace(text) != "" {
		files = append(files, gobinFile{Name: "untitled", ContentType: "text/plain; charset=utf-8", Content: []byte(text)})
	}
	attachments, _ := e.Data.OptAttachments("files")
	if len(files) == 0 && len(attachments) == 0 {
		return e.CreateMessage(ui.CreateError("Type some text or add a file to upload"))
	}
	// Downloading and uploading can take longer than the three seconds Discord waits for a reply.
	if err := e.DeferCreateMessage(e.Vars["visibility"] == "private"); err != nil {
		return err
	}
	uploaded, skipped := textFiles(e.Ctx, attachments)
	files = append(files, uploaded...)
	if len(files) == 0 {
		_, err := e.UpdateInteractionResponse(ui.UpdateError("None of those files are text under 1 MB"))
		return err
	}
	link, err := uploadToGobin(e.Ctx, c.gobinURL(), files)
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to upload", err))
		return err
	}
	_, err = e.UpdateInteractionResponse(ui.Update(uploadReply(link, skipped)))
	return err
}
