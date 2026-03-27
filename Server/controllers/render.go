package controllers

import "net/http"

type RenderFunc func(http.ResponseWriter, *http.Request, string, any)

var render RenderFunc

func SetRender(fn RenderFunc) {
	render = fn
}
