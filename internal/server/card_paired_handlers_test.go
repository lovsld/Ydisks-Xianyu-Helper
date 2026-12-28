package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// TestCardPairedItemsEndpoint 验证“卡密+照片”库存条目四个版本化 operation 的真实成功响应、
// 重复密钥、缺失卡面照片、非法状态过滤、类型守卫和已发出条目保护均符合 OpenAPI 契约。
func TestCardPairedItemsEndpoint(t *testing.T) {
	// uploadDir 是图片上传的临时存储根，避免污染真实数据目录。
	t.Setenv("XIANYU_UPLOAD_DIR", t.TempDir())
	// srv、_, cleanup 分别是被测 HTTP 服务、无需直接访问的存储和资源释放函数。
	srv, _, cleanup := newTestServer(t)
	defer cleanup()
	// handler 是包含卡密版本化路由的真实 chi Router。
	handler := srv.Router()
	// session 是管理员会话 Cookie。
	session := loginHelper(t, handler)

	// keyImageID 是卡面照片入库后的资源库图片主键。
	keyImageID := uploadLibraryPNGForPairedTest(t, handler, session, "key.png", libraryPNG)
	// receiptImageID 是小票照片入库后的资源库图片主键。
	receiptImageID := uploadLibraryPNGForPairedTest(t, handler, session, "receipt.png", libraryPNG)
	if keyImageID == 0 || receiptImageID == 0 {
		t.Fatalf("测试图片上传失败: key=%d receipt=%d", keyImageID, receiptImageID)
	}

	// 创建 paired 类型卡密组。
	// createRequest 是创建卡密组的版本化请求。
	createRequest := httptest.NewRequest(http.MethodPost, "/api/v1/cards", strings.NewReader(`{"name":"卡密+照片测试组","type":"paired","enabled":true}`))
	createRequest.AddCookie(session)
	// createRecorder 捕获创建响应。
	createRecorder := httptest.NewRecorder()
	handler.ServeHTTP(createRecorder, createRequest)
	assertOpenAPISuccessResponse(t, createRequest, createRecorder)
	// createdCard 保存创建响应解码后的数值主键。
	var createdCard struct {
		// ID 是服务端分配的卡密组标识。
		ID int64 `json:"id"`
	}
	// decodeErr 表示创建响应无法解码的失败原因。
	if decodeErr := json.Unmarshal(createRecorder.Body.Bytes(), &createdCard); decodeErr != nil || createdCard.ID <= 0 {
		t.Fatalf("读取创建卡密组标识失败: %v %s", decodeErr, createRecorder.Body.String())
	}
	// cardID 是 URL 路径使用的真实卡密组标识字符串。
	cardID := strconv.FormatInt(createdCard.ID, 10)

	// 录入一条带卡面照片与小票照片的未售密钥。
	// addRequest 是录入库存条目的成功请求。
	addRequest := httptest.NewRequest(http.MethodPost, "/api/v1/cards/"+cardID+"/paired-items",
		strings.NewReader(`{"code":" KEY-0001 ","key_image_id":`+strconv.FormatInt(keyImageID, 10)+`, "receipt_image_id":`+strconv.FormatInt(receiptImageID, 10)+`}`))
	addRequest.AddCookie(session)
	// addRecorder 捕获录入响应。
	addRecorder := httptest.NewRecorder()
	handler.ServeHTTP(addRecorder, addRequest)
	assertOpenAPISuccessResponse(t, addRequest, addRecorder)
	// addedItem 保存录入响应解码后的新条目主键。
	var addedItem struct {
		// Success 表示录入是否完成。
		Success bool `json:"success"`
		// ID 是新库存条目主键。
		ID int64 `json:"id"`
	}
	// addDecodeErr 表示录入响应无法解码的失败原因。
	if addDecodeErr := json.Unmarshal(addRecorder.Body.Bytes(), &addedItem); addDecodeErr != nil || !addedItem.Success || addedItem.ID <= 0 {
		t.Fatalf("读取录入条目标识失败: %v %s", addDecodeErr, addRecorder.Body.String())
	}
	// itemID 是 URL 路径使用的真实条目主键字符串。
	itemID := strconv.FormatInt(addedItem.ID, 10)

	// 重复密钥（去空白后相同）必须返回 409 冲突。
	// duplicateRequest 是重复录入请求。
	duplicateRequest := httptest.NewRequest(http.MethodPost, "/api/v1/cards/"+cardID+"/paired-items",
		strings.NewReader(`{"code":"KEY-0001","key_image_id":`+strconv.FormatInt(keyImageID, 10)+`}`))
	duplicateRequest.AddCookie(session)
	// duplicateRecorder 捕获冲突响应。
	duplicateRecorder := httptest.NewRecorder()
	handler.ServeHTTP(duplicateRecorder, duplicateRequest)
	assertOpenAPIResponse(t, duplicateRequest, duplicateRecorder)
	if duplicateRecorder.Code != http.StatusConflict {
		t.Fatalf("重复密钥应返回 409，got %d body=%s", duplicateRecorder.Code, duplicateRecorder.Body.String())
	}

	// 缺失卡面照片必须返回 400 校验错误。
	// missingImageRequest 是无效录入请求。
	missingImageRequest := httptest.NewRequest(http.MethodPost, "/api/v1/cards/"+cardID+"/paired-items",
		strings.NewReader(`{"code":"KEY-0002","key_image_id":0}`))
	missingImageRequest.AddCookie(session)
	// missingImageRecorder 捕获校验错误响应。
	missingImageRecorder := httptest.NewRecorder()
	handler.ServeHTTP(missingImageRecorder, missingImageRequest)
	assertOpenAPIResponse(t, missingImageRequest, missingImageRecorder)
	if missingImageRecorder.Code != http.StatusBadRequest {
		t.Fatalf("缺失卡面照片应返回 400，got %d body=%s", missingImageRecorder.Code, missingImageRecorder.Body.String())
	}

	// 引用不存在的资源库图片必须返回 400。
	// foreignImageRequest 是图片归属校验失败的录入请求。
	foreignImageRequest := httptest.NewRequest(http.MethodPost, "/api/v1/cards/"+cardID+"/paired-items",
		strings.NewReader(`{"code":"KEY-0003","key_image_id":999999}`))
	foreignImageRequest.AddCookie(session)
	// foreignImageRecorder 捕获校验错误响应。
	foreignImageRecorder := httptest.NewRecorder()
	handler.ServeHTTP(foreignImageRecorder, foreignImageRequest)
	assertOpenAPIResponse(t, foreignImageRequest, foreignImageRecorder)
	if foreignImageRecorder.Code != http.StatusBadRequest {
		t.Fatalf("无效图片引用应返回 400，got %d body=%s", foreignImageRecorder.Code, foreignImageRecorder.Body.String())
	}

	// 按未售状态读取条目列表，验证密钥文本已去首尾空白且两张照片主键回显。
	// listRequest 是带状态过滤的成功列表请求。
	listRequest := httptest.NewRequest(http.MethodGet, "/api/v1/cards/"+cardID+"/paired-items?status=unsold", nil)
	listRequest.AddCookie(session)
	// listRecorder 捕获列表响应。
	listRecorder := httptest.NewRecorder()
	handler.ServeHTTP(listRecorder, listRequest)
	assertOpenAPISuccessResponse(t, listRequest, listRecorder)
	// items 保存列表响应解码后的条目集合。
	var items []pairedItemResponse
	// listDecodeErr 表示列表响应无法解码的失败原因。
	if listDecodeErr := json.Unmarshal(listRecorder.Body.Bytes(), &items); listDecodeErr != nil || len(items) != 1 {
		t.Fatalf("列表结果异常: %v %+v", listDecodeErr, listRecorder.Body.String())
	}
	// item 是唯一的未售条目。
	item := items[0]
	if item.Code != "KEY-0001" || item.KeyImageID != keyImageID || item.ReceiptImageID != receiptImageID || item.Status != "unsold" {
		t.Fatalf("条目内容异常: %+v", item)
	}

	// 非法状态过滤必须返回 400。
	// badStatusRequest 是无效过滤请求。
	badStatusRequest := httptest.NewRequest(http.MethodGet, "/api/v1/cards/"+cardID+"/paired-items?status=bogus", nil)
	badStatusRequest.AddCookie(session)
	// badStatusRecorder 捕获校验错误响应。
	badStatusRecorder := httptest.NewRecorder()
	handler.ServeHTTP(badStatusRecorder, badStatusRequest)
	assertOpenAPIResponse(t, badStatusRequest, badStatusRecorder)
	if badStatusRecorder.Code != http.StatusBadRequest {
		t.Fatalf("非法状态过滤应返回 400，got %d", badStatusRecorder.Code)
	}

	// 替换未售条目的照片（小票照片清零表示清除）。
	// updateRequest 是照片修改的成功请求。
	updateRequest := httptest.NewRequest(http.MethodPut, "/api/v1/cards/"+cardID+"/paired-items/"+itemID,
		strings.NewReader(`{"key_image_id":`+strconv.FormatInt(keyImageID, 10)+`,"receipt_image_id":0}`))
	updateRequest.AddCookie(session)
	// updateRecorder 捕获修改响应。
	updateRecorder := httptest.NewRecorder()
	handler.ServeHTTP(updateRecorder, updateRequest)
	assertOpenAPISuccessResponse(t, updateRequest, updateRecorder)
	if !strings.Contains(updateRecorder.Body.String(), `"success":true`) {
		t.Fatalf("照片修改响应异常: %s", updateRecorder.Body.String())
	}

	// 删除未售条目成功。
	// deleteRequest 是删除的成功请求。
	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/v1/cards/"+cardID+"/paired-items/"+itemID, nil)
	deleteRequest.AddCookie(session)
	// deleteRecorder 捕获删除响应。
	deleteRecorder := httptest.NewRecorder()
	handler.ServeHTTP(deleteRecorder, deleteRequest)
	assertOpenAPISuccessResponse(t, deleteRequest, deleteRecorder)

	// 再次删除已不存在的条目必须返回 409 保护错误。
	// deleteAgainRequest 是重复删除请求。
	deleteAgainRequest := httptest.NewRequest(http.MethodDelete, "/api/v1/cards/"+cardID+"/paired-items/"+itemID, nil)
	deleteAgainRequest.AddCookie(session)
	// deleteAgainRecorder 捕获冲突响应。
	deleteAgainRecorder := httptest.NewRecorder()
	handler.ServeHTTP(deleteAgainRecorder, deleteAgainRequest)
	assertOpenAPIResponse(t, deleteAgainRequest, deleteAgainRecorder)
	if deleteAgainRecorder.Code != http.StatusConflict {
		t.Fatalf("重复删除应返回 409，got %d body=%s", deleteAgainRecorder.Code, deleteAgainRecorder.Body.String())
	}

	// 非 paired 类型卡密组录入条目必须返回 400 类型守卫。
	// dataCardRequest 是创建 data 卡密组的请求。
	dataCardRequest := httptest.NewRequest(http.MethodPost, "/api/v1/cards", strings.NewReader(`{"name":"数据卡守卫","type":"data","data_content":"K1","enabled":true}`))
	dataCardRequest.AddCookie(session)
	// dataCardRecorder 捕获创建响应。
	dataCardRecorder := httptest.NewRecorder()
	handler.ServeHTTP(dataCardRecorder, dataCardRequest)
	assertOpenAPISuccessResponse(t, dataCardRequest, dataCardRecorder)
	// dataCard 保存 data 卡密组主键。
	var dataCard struct {
		// ID 是服务端分配的卡密组标识。
		ID int64 `json:"id"`
	}
	// dataDecodeErr 表示 data 卡密组创建响应无法解码的失败原因。
	if dataDecodeErr := json.Unmarshal(dataCardRecorder.Body.Bytes(), &dataCard); dataDecodeErr != nil || dataCard.ID <= 0 {
		t.Fatalf("读取 data 卡密组标识失败: %v", dataDecodeErr)
	}
	// wrongTypeRequest 是向 data 卡密组录入条目的请求。
	wrongTypeRequest := httptest.NewRequest(http.MethodPost, "/api/v1/cards/"+strconv.FormatInt(dataCard.ID, 10)+"/paired-items",
		strings.NewReader(`{"code":"KEY-0009","key_image_id":`+strconv.FormatInt(keyImageID, 10)+`}`))
	wrongTypeRequest.AddCookie(session)
	// wrongTypeRecorder 捕获类型守卫响应。
	wrongTypeRecorder := httptest.NewRecorder()
	handler.ServeHTTP(wrongTypeRecorder, wrongTypeRequest)
	assertOpenAPIResponse(t, wrongTypeRequest, wrongTypeRecorder)
	if wrongTypeRecorder.Code != http.StatusBadRequest {
		t.Fatalf("非 paired 类型应返回 400，got %d body=%s", wrongTypeRecorder.Code, wrongTypeRecorder.Body.String())
	}

	// 删除 paired 卡密组成功，级联清理库存条目。
	// deletePairedRequest 是删除卡密组的成功请求。
	deletePairedRequest := httptest.NewRequest(http.MethodDelete, "/api/v1/cards/"+cardID, nil)
	deletePairedRequest.AddCookie(session)
	// deletePairedRecorder 捕获删除响应。
	deletePairedRecorder := httptest.NewRecorder()
	handler.ServeHTTP(deletePairedRecorder, deletePairedRequest)
	assertOpenAPISuccessResponse(t, deletePairedRequest, deletePairedRecorder)
}

// uploadLibraryPNGForPairedTest 上传一张 PNG 测试图片并返回入库后的资源库图片主键；上传失败时返回 0。
func uploadLibraryPNGForPairedTest(t *testing.T, handler http.Handler, session *http.Cookie, filename string, content []byte) int64 {
	t.Helper()
	// body、contentType 是 multipart 上传请求体及其 Content-Type。
	body, contentType := libraryUploadBody(t, map[string][]byte{filename: content})
	// recorder 捕获上传响应。
	recorder := libraryRequest(t, handler, session, http.MethodPost, "/api/v1/library/images", contentType, body)
	// upload 保存上传响应解码后的逐文件结果。
	var upload libraryImageUploadResponse
	// decodeErr 表示上传响应无法解码的失败原因。
	if decodeErr := json.Unmarshal(recorder.Body.Bytes(), &upload); decodeErr != nil {
		t.Fatalf("解码图片上传响应失败: %v %s", decodeErr, recorder.Body.String())
	}
	// 上传全部成功时只会有一个入库图片；逐结果读取主键。
	for _, result := range upload.Results {
		if result.Image != nil {
			return result.Image.ID
		}
	}
	return 0
}
