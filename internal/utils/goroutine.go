package utils

// var goroutineQue = make(chan struct{}, 30)

// func Go(fn func()) {
// 	goroutineQue <- struct{}{}
// 	go func() {
// 		defer func() {
// 			if err := recover(); err != nil {
// 				fmt.Println(FmtStack(err))
// 			}
// 			<-goroutineQue
// 			log.Println("goroutineNum:", len(goroutineQue))
// 		}()
// 		fn()
// 	}()
// }

// func FmtStack(note any) string {
// 	// 获取调用栈
// 	stack := make([]byte, 4096)
// 	n := runtime.Stack(stack, false)

// 	// 打印日志
// 	res := ""
// 	res += "======= FMT STACK =======\n"
// 	res += fmt.Sprintf("Time     : %s\n", time.Now().Format(time.RFC3339))
// 	res += fmt.Sprintf("Note    : %v\n", note)
// 	res += fmt.Sprintf("Stack    :\n%s\n", string(stack[:n]))
// 	res += "================================\n"
// 	return res
// }
