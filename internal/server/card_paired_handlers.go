package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"xianyu-go/internal/auth"

	cardsapp "xianyu-go/internal/application/cards"
)

// pairedItemResponse 是“卡密+照片”库存条目的具名响应 DTO；密钥文本只对所有者返回，与售出台账同语义。
type pairedItemResponse struct {
	// ID 是库存条目主键。
	ID int64 `json:"id"`
	// CardID 是所属卡密组主键。
	CardID int64 `json:"card_id"`
	// Code 是实际发给买家的密钥文本。
	Code string `json:"code"`
	// KeyImageID 是卡面照片的资源库图片主键。
	KeyImageID int64 `json:"key_image_id"`
	// ReceiptImageID 是小票照片的资源库图片主键；0 表示未配置。
	ReceiptImageID int64 `json:"receipt_image_id"`
	// Status 取 unsold、reserved 或 sold。
	Status string `json:"status"`
	// SaleRecordID 是扣减发货时关联的售出台账主键；未售时为 0。
	SaleRecordID int64 `json:"sale_record_id"`
	// CreatedAt 是录入时间（Unix 秒）。
	CreatedAt int64 `json:"created_at"`
	// SoldAt 是确认发出时间（Unix 秒）；未确认售出时为 0。
	SoldAt int64 `json:"sold_at"`
}

// pairedItemMutationRequest 是录入库存条目的具名请求 DTO；卡面照片必填、小票照片可选。
type pairedItemMutationRequest struct {
	// Code 是密钥文本，去除首尾空白后不能为空，同组内重复密钥会被拒绝。
	Code string `json:"code"`
	// KeyImageID 是卡面照片的资源库图片主键。
	KeyImageID int64 `json:"key_image_id"`
	// ReceiptImageID 是小票照片的资源库图片主键；0 或省略表示未配置。
	ReceiptImageID int64 `json:"receipt_image_id"`
}

// pairedItemImagesRequest 是替换条目照片的具名请求 DTO；密钥文本不允许在此修改。
type pairedItemImagesRequest struct {
	// KeyImageID 是卡面照片的新资源库图片主键。
	KeyImageID int64 `json:"key_image_id"`
	// ReceiptImageID 是小票照片的新资源库图片主键；0 表示清除小票照片。
	ReceiptImageID int64 `json:"receipt_image_id"`
}

// listPairedItems 解析路径与状态过滤，由应用服务校验归属和类型后读取库存条目。
func (s *Server) listPairedItems(w http.ResponseWriter, r *http.Request) {
	// cardID、parseErr 保存路径中的卡券标识及数字解析错误。
	cardID, parseErr := strconv.ParseInt(chi.URLParam(r, "card_id"), 10, 64)
	if parseErr != nil {
		writeErr(w, http.StatusBadRequest, "无效卡券ID")
		return
	}
	// session 是认证中间件注入的当前用户会话。
	session := auth.SessionFromContext(r.Context())
	// items、err 保存应用服务返回的库存条目及业务或持久化错误。
	items, err := s.cardsApplication().ListPairedItems(r.Context(), session.UserID, cardID, r.URL.Query().Get("status"))
	if err != nil {
		writePairedError(w, r, err, "查询")
		return
	}
	writeJSON(w, http.StatusOK, newPairedItemResponses(items))
}

// addPairedItem 解码请求体并由应用服务完成输入校验、归属校验后录入一条未售密钥。
func (s *Server) addPairedItem(w http.ResponseWriter, r *http.Request) {
	// cardID、parseErr 保存路径中的卡券标识及数字解析错误。
	cardID, parseErr := strconv.ParseInt(chi.URLParam(r, "card_id"), 10, 64)
	if parseErr != nil {
		writeErr(w, http.StatusBadRequest, "无效卡券ID")
		return
	}
	// request 是当前录入请求的具名 HTTP DTO。
	var request pairedItemMutationRequest
	// err 是当前请求 JSON 解码错误。
	if err := decodeJSON(r, &request); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// session 是认证中间件注入的当前用户会话。
	session := auth.SessionFromContext(r.Context())
	// id、addErr 保存新条目主键及应用服务返回的业务或持久化错误。
	id, addErr := s.cardsApplication().AddPairedItem(r.Context(), session.UserID, cardID, cardsapp.PairedItem{
		Code: request.Code, KeyImageID: request.KeyImageID, ReceiptImageID: request.ReceiptImageID,
	})
	if addErr != nil {
		writePairedError(w, r, addErr, "录入")
		return
	}
	writeJSON(w, http.StatusOK, mutationIDResponse{Success: true, ID: id})
}

// updatePairedItem 解码请求体并由应用服务校验归属和类型后替换一条未售密钥的照片。
func (s *Server) updatePairedItem(w http.ResponseWriter, r *http.Request) {
	// cardID、itemID、parseErr 保存路径中的卡券与条目标识及数字解析错误。
	cardID, cardErr := strconv.ParseInt(chi.URLParam(r, "card_id"), 10, 64)
	// itemID、itemErr 保存路径中的库存条目主键及解析错误。
	itemID, itemErr := strconv.ParseInt(chi.URLParam(r, "item_id"), 10, 64)
	if cardErr != nil || itemErr != nil {
		writeErr(w, http.StatusBadRequest, "无效卡券或条目ID")
		return
	}
	// request 是当前照片替换请求的具名 HTTP DTO。
	var request pairedItemImagesRequest
	// err 是当前请求 JSON 解码错误。
	if err := decodeJSON(r, &request); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// session 是认证中间件注入的当前用户会话。
	session := auth.SessionFromContext(r.Context())
	// updateErr 是应用服务返回的业务校验、所有权或持久化错误。
	updateErr := s.cardsApplication().UpdatePairedItem(r.Context(), session.UserID, cardID, itemID, cardsapp.PairedItem{
		KeyImageID: request.KeyImageID, ReceiptImageID: request.ReceiptImageID,
	})
	if updateErr != nil {
		writePairedError(w, r, updateErr, "修改")
		return
	}
	writeJSON(w, http.StatusOK, operationResponse{Success: true})
}

// deletePairedItem 由应用服务校验归属和类型后删除一条未售密钥；已发出条目被数据库守卫拒绝。
func (s *Server) deletePairedItem(w http.ResponseWriter, r *http.Request) {
	// cardID、itemID、parseErr 保存路径中的卡券与条目标识及数字解析错误。
	cardID, cardErr := strconv.ParseInt(chi.URLParam(r, "card_id"), 10, 64)
	// itemID、itemErr 保存路径中的库存条目主键及解析错误。
	itemID, itemErr := strconv.ParseInt(chi.URLParam(r, "item_id"), 10, 64)
	if cardErr != nil || itemErr != nil {
		writeErr(w, http.StatusBadRequest, "无效卡券或条目ID")
		return
	}
	// session 是认证中间件注入的当前用户会话。
	session := auth.SessionFromContext(r.Context())
	// err 是应用服务返回的业务校验、所有权或持久化错误。
	err := s.cardsApplication().DeletePairedItem(r.Context(), session.UserID, cardID, itemID)
	if err != nil {
		writePairedError(w, r, err, "删除")
		return
	}
	writeJSON(w, http.StatusOK, operationResponse{Success: true})
}

// newPairedItemResponses 批量转换应用层库存条目，避免 HTTP 层暴露数据库模型。
func newPairedItemResponses(items []cardsapp.PairedItem) []pairedItemResponse {
	// result 是转换后的条目 DTO 列表，空输入返回非 nil 空切片以便 JSON 编码为 []。
	result := make([]pairedItemResponse, 0, len(items))
	// item 是当前待转换的应用层库存条目。
	for _, item := range items {
		result = append(result, pairedItemResponse{
			ID: item.ID, CardID: item.CardID, Code: item.Code,
			KeyImageID: item.KeyImageID, ReceiptImageID: item.ReceiptImageID,
			Status: item.Status, SaleRecordID: item.SaleRecordID,
			CreatedAt: item.CreatedAt, SoldAt: item.SoldAt,
		})
	}
	return result
}

// writePairedError 把卡密+照片库存用例的稳定业务错误映射为 HTTP 状态码与统一错误信封；
// action 是失败操作的中文名称，用于内部错误日志与响应文案。
func writePairedError(w http.ResponseWriter, r *http.Request, err error, action string) {
	// validationError 用于识别可直接返回客户端的稳定业务校验提示。
	var validationError *cardsapp.ValidationError
	switch {
	case errors.As(err, &validationError):
		writeErr(w, http.StatusBadRequest, validationError.Error())
	case errors.Is(err, cardsapp.ErrPairedImageRequired), errors.Is(err, cardsapp.ErrPairedLibraryImageMissing),
		errors.Is(err, cardsapp.ErrPairedNotType):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, cardsapp.ErrPairedCodeDuplicate), errors.Is(err, cardsapp.ErrPairedItemLocked):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, cardsapp.ErrNotFound), errors.Is(err, cardsapp.ErrInvalidCardID):
		writeErr(w, http.StatusNotFound, "卡券不存在")
	case errors.Is(err, cardsapp.ErrForbidden):
		writeErr(w, http.StatusForbidden, "无权操作该卡密组")
	default:
		writeInternalErr(w, r, http.StatusInternalServerError, action+"失败", err)
	}
}
