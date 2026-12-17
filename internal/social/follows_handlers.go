package social

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
)

func (h *Handlers) studios(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Studios(r.Context())
	if err != nil {
		h.internal(w, err)
		return
	}
	public(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) studio(w http.ResponseWriter, r *http.Request) {
	page, err := h.svc.Studio(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		h.fail(w, err)
		return
	}
	public(w)
	httpx.JSON(w, http.StatusOK, page)
}

func (h *Handlers) follow(w http.ResponseWriter, r *http.Request) {
	h.followOrNot(w, r, true)
}

func (h *Handlers) unfollow(w http.ResponseWriter, r *http.Request) {
	h.followOrNot(w, r, false)
}

func (h *Handlers) followOrNot(w http.ResponseWriter, r *http.Request, on bool) {
	id, ok := pathInt(r, "id")
	if !ok {
		badRequest(w)
		return
	}
	ctx, typ := r.Context(), chi.URLParam(r, "type")
	userID := auth.User(ctx).UserID
	var res Followed
	var err error
	if on {
		res, err = h.svc.Follow(ctx, userID, typ, id)
	} else {
		res, err = h.svc.Unfollow(ctx, userID, typ, id)
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handlers) myFollows(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Follows(r.Context(), auth.User(r.Context()).UserID)
	if err != nil {
		h.internal(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handlers) animeState(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		badRequest(w)
		return
	}
	res, err := h.svc.AnimeState(r.Context(), auth.User(r.Context()).UserID, id)
	if err != nil {
		h.internal(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, res)
}

type rateBody struct {
	AnimeID int64 `json:"anime_id"`
	Score   int   `json:"score"`
}

func (h *Handlers) rate(w http.ResponseWriter, r *http.Request) {
	var in rateBody
	if err := httpx.Decode(w, r, &in); err != nil || in.AnimeID <= 0 {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	res, err := h.svc.Rate(r.Context(), auth.User(r.Context()).UserID, in.AnimeID, in.Score)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// public marks a viewer-independent response as cacheable for a minute.
func public(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
}
